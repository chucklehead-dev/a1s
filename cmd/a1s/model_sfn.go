package main

// Step Functions entry points:
//   1. `enter` on AWS::StepFunctions::StateMachine rows opens executions in
//      the stream pane (executions-as-stream-source).
//   2. `p` (produce/start) from the event-stream pane while a KindSFN source
//      is active opens $EDITOR for the input JSON, then confirms and fires
//      StartExecution.
//
// The start-execution flow mirrors kinesis_produce.go: two-phase editor
// round-trip gated by m.readOnly.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// sfnStartFlow tracks the state of one in-flight start-execution round-trip.
// Zero value = idle.
type sfnStartFlow struct {
	// gen stale-guards async StartExecution results.
	gen int

	// phase tracks the step:
	//   "" = idle
	//   "editor" = $EDITOR open
	//   "starting" = StartExecution in flight
	phase string

	// payloadPath is the temp file handed to $EDITOR; stale-close guard.
	payloadPath string

	// starter is the live SFNExecutionStarter from the active stream source.
	starter awsclient.SFNExecutionStarter
	// stateMachineARN and stateMachineName are resolved at open time.
	stateMachineARN  string
	stateMachineName string
}

// sfnStartEditorClosedMsg is the local EditorClosedMsg variant for the SFN
// start-execution flow. Distinct from kinesisProduceEditorClosedMsg so
// model_update.go's type-switch can route them independently.
type sfnStartEditorClosedMsg struct {
	Path string
	Err  error
}

// sfnStartResultMsg carries the outcome of one StartExecution call.
type sfnStartResultMsg struct {
	Gen          int
	ExecutionARN string
	Err          error
}

// openSFNExecutionStream opens the event-stream pane for the given state machine ARN.
func (m *model) openSFNExecutionStream(stateMachineARN string) tea.Cmd {
	if m.aws == nil {
		return nil
	}
	src := &streams.SFNSource{
		Client:          m.aws.sfnAdapter(),
		StateMachineARN: stateMachineARN,
	}
	// Use the last segment of the ARN as the label (the state machine name).
	label := arnFinalLabel(stateMachineARN)
	return m.openEventStream(streams.KindSFN, src, label)
}

// openSFNStart is the entry point for the `p` key: gated by readOnly, resolves
// the source's starter, writes a temp file, and opens $EDITOR.
func (m *model) openSFNStart() tea.Cmd {
	if m.readOnlyGate() {
		return nil
	}
	// The pane must be showing an SFN source.
	src, ok := m.streams.Pane.Source.(*streams.SFNSource)
	if !ok || src == nil {
		return nil
	}
	flow := &m.sfnStart
	flow.gen++
	flow.phase = "editor"
	flow.stateMachineARN = src.StateMachineARN
	flow.stateMachineName = arnFinalLabel(src.StateMachineARN)
	flow.starter = m.aws.sfnAdapter()
	flow.payloadPath = ""

	template := fmt.Sprintf("# Input JSON for state machine: %s\n# Delete this comment before saving.\n{}\n", flow.stateMachineName)
	path, err := editbuf.WriteTempFile("sfn-start", template)
	if err != nil {
		m.status = "⚠ could not create temp file: " + err.Error()
		flow.phase = ""
		return nil
	}
	flow.payloadPath = path
	m.status = ""
	return tea.ExecProcess(editbuf.Command(path), func(execErr error) tea.Msg {
		return sfnStartEditorClosedMsg{Path: path, Err: execErr}
	})
}

// handleSFNStartEditorClosed processes the $EDITOR exit for the start flow.
func (m *model) handleSFNStartEditorClosed(msg sfnStartEditorClosedMsg) tea.Cmd {
	flow := &m.sfnStart
	if flow.phase != "editor" || flow.payloadPath == "" || msg.Path != flow.payloadPath {
		return nil
	}
	if msg.Err != nil {
		m.status = "⚠ editor failed: " + msg.Err.Error()
		flow.phase = ""
		return nil
	}
	raw, err := os.ReadFile(flow.payloadPath)
	if err != nil {
		m.status = "⚠ could not read input file: " + err.Error()
		flow.phase = ""
		return nil
	}
	// Strip comment header.
	body := stripSFNComments(string(raw))
	if strings.TrimSpace(body) == "" {
		m.status = "start-execution cancelled (empty input)"
		flow.phase = ""
		return nil
	}
	inputJSON := strings.TrimSpace(body)
	flow.phase = "starting"
	m.status = "starting execution…"
	starter := flow.starter
	smARN := flow.stateMachineARN
	gen := flow.gen
	return tea.Batch(m.SetBusy(true), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		arn, err := starter.StartExecution(ctx, smARN, "", inputJSON)
		return sfnStartResultMsg{Gen: gen, ExecutionARN: arn, Err: err}
	})
}

// handleSFNStartResult lands the async StartExecution outcome.
func (m *model) handleSFNStartResult(msg sfnStartResultMsg) tea.Cmd {
	flow := &m.sfnStart
	if msg.Gen != flow.gen {
		return nil
	}
	flow.phase = ""
	cmd := m.SetBusy(false)
	if msg.Err != nil {
		m.status = "⚠ start execution failed: " + msg.Err.Error()
	} else {
		label := arnFinalLabel(msg.ExecutionARN)
		m.status = "execution started: " + label
	}
	return cmd
}

// stripSFNComments removes leading '#' comment lines from a start-execution
// input payload so the user can write annotations without them ending up in
// the JSON.
func stripSFNComments(s string) string {
	lines := strings.Split(s, "\n")
	var out []string
	inHeader := true
	for _, l := range lines {
		if inHeader && (strings.HasPrefix(l, "#") || strings.TrimSpace(l) == "") {
			continue
		}
		inHeader = false
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// arnFinalLabel extracts the last segment of an ARN for use as a human-readable
// label. For SFN ARNs like
// arn:aws:states:us-east-1:123:stateMachine:my-machine, returns "my-machine".
func arnFinalLabel(arn string) string {
	if i := strings.LastIndexByte(arn, ':'); i >= 0 {
		return arn[i+1:]
	}
	return arn
}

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

	// editor is the shared $EDITOR round-trip (temp file, stale guard, strip,
	// cleanup — see editbuf.Flow).
	editor editbuf.Flow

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

	template := fmt.Sprintf("# Input JSON for state machine: %s\n# Delete this comment before saving.\n{}\n", flow.stateMachineName)
	cmd, err := flow.editor.Open("sfn-start", template, func(path string, execErr error) tea.Msg {
		return sfnStartEditorClosedMsg{Path: path, Err: execErr}
	})
	if err != nil {
		m.status = "⚠ could not create temp file: " + err.Error()
		flow.phase = ""
		return nil
	}
	m.status = ""
	return cmd
}

// handleSFNStartEditorClosed processes the $EDITOR exit for the start flow.
// Stale closes are dropped by the shared flow's path guard; the temp file is
// removed on every matched outcome.
func (m *model) handleSFNStartEditorClosed(msg sfnStartEditorClosedMsg) tea.Cmd {
	flow := &m.sfnStart
	if flow.phase != "editor" {
		return nil
	}
	res := flow.editor.Close(msg.Path, msg.Err, editbuf.StripCommentHeader)
	switch res.Kind {
	case editbuf.ResultStale:
		return nil
	case editbuf.ResultEditorErr:
		m.status = "⚠ editor failed: " + res.Err.Error()
		flow.phase = ""
		return nil
	case editbuf.ResultReadErr:
		m.status = "⚠ could not read input file: " + res.Err.Error()
		flow.phase = ""
		return nil
	case editbuf.ResultEmpty:
		m.status = "start-execution cancelled (empty input)"
		flow.phase = ""
		return nil
	}
	inputJSON := strings.TrimSpace(res.Body)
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

// arnFinalLabel extracts the last segment of an ARN for use as a human-readable
// label. For SFN ARNs like
// arn:aws:states:us-east-1:123:stateMachine:my-machine, returns "my-machine".
func arnFinalLabel(arn string) string {
	if i := strings.LastIndexByte(arn, ':'); i >= 0 {
		return arn[i+1:]
	}
	return arn
}

// sfnSurfaceHelpRows returns the documented in-surface keys for the Step
// Functions executions pane. Single-sourced from the same binding dispatch
// matches (km.Produce in streams_host.go).
func sfnSurfaceHelpRows(km keyMap) []helpRow {
	return []helpRow{
		{key: km.Produce.Help().Key, desc: "start execution", note: "in the executions pane"},
	}
}

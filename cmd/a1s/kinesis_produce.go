package main

// Kinesis produce flow: `p` from the event-stream pane while a KindKinesis
// source is active. Two-phase editor round-trip:
//
//  1. $EDITOR opens with a blank template (or the selected record body for
//     re-send); user writes the record payload and saves.
//  2. An inline partition-key prompt appears at the bottom of the pane;
//     enter confirms, esc cancels.
//  3. PutRecord fires; a status note confirms delivery.
//
// The flow is gated by m.readOnly: if read-only mode is active, `p` surfaces
// the standard "⚠ read-only mode" status notice and returns without opening.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// kinesisProduce tracks the state of one in-flight produce round-trip.
// Zero value = idle.
type kinesisProduce struct {
	// gen stale-guards async PutRecord results.
	gen int

	// Phase tracks the step in the produce flow:
	//   "" = idle
	//   "editor"  = $EDITOR open (matched by payloadPath on EditorClosedMsg)
	//   "prompt"  = inline partition-key prompt focused
	//   "putting" = PutRecord in flight
	phase string

	// payloadPath is the temp file handed to $EDITOR; stale-close guard.
	payloadPath string
	// payload is the validated body (bytes) after the editor closes.
	payload []byte

	// producer is the live KinesisProducer from the active stream source.
	producer awsclient.KinesisProducer
	// streamName and partitionKeyPrompt are resolved at open time.
	streamName string

	// partitionKeyPrompt is the inline single-line prompt for the partition key.
	partitionKeyPrompt tuiprompt.Model
	// promptFocused reports whether the partition-key prompt owns text input.
	promptFocused bool
}

// kinesisProduceEditorClosedMsg is the local EditorClosedMsg variant for
// the Kinesis produce flow. It is distinct from invoke.EditorClosedMsg so
// model_update.go's type-switch can route them independently.
type kinesisProduceEditorClosedMsg struct {
	Path string
	Err  error
}

// kinesisProduceResultMsg carries the outcome of one PutRecord call.
type kinesisProduceResultMsg struct {
	Gen int
	Err error
}

// openKinesisProduce is the entry point for the `p` key: gated by readOnly,
// resolves the source's KinesisProducer, writes a temp file, and opens $EDITOR.
// The optional preload body is used when re-sending an existing record; it
// defaults to an empty JSON object template.
func (m *model) openKinesisProduce() tea.Cmd {
	if m.readOnlyGate() {
		return nil
	}
	// The pane must be showing a Kinesis source.
	src, ok := m.streams.Pane.Source.(*streams.KinesisSource)
	if !ok || src == nil {
		return nil
	}
	prod := &m.kinesisProduce
	prod.gen++
	prod.phase = "editor"
	prod.streamName = src.StreamName
	prod.producer = src.Client
	prod.payload = nil
	prod.payloadPath = ""
	prod.partitionKeyPrompt = tuiprompt.New()
	prod.partitionKeyPrompt.SetValue("")
	prod.promptFocused = false

	// Write a blank template; content is freeform (JSON, plaintext).
	template := fmt.Sprintf("# Record body for stream: %s\n# Delete this comment before saving.\n", src.StreamName)
	path, err := editbuf.WriteTempFile("kinesis-produce", template)
	if err != nil {
		m.status = "⚠ could not create temp file: " + err.Error()
		prod.phase = ""
		return nil
	}
	prod.payloadPath = path
	m.status = ""
	return tea.ExecProcess(editbuf.Command(path), func(execErr error) tea.Msg {
		return kinesisProduceEditorClosedMsg{Path: path, Err: execErr}
	})
}

// handleKinesisProduceEditorClosed processes the $EDITOR exit for the produce
// flow. Path-mismatch closes are dropped (stale guard). On a valid close the
// body has its comment header stripped; an empty body cancels the flow.
func (m *model) handleKinesisProduceEditorClosed(msg kinesisProduceEditorClosedMsg) tea.Cmd {
	prod := &m.kinesisProduce
	if prod.phase != "editor" || prod.payloadPath == "" || msg.Path != prod.payloadPath {
		return nil
	}
	if msg.Err != nil {
		m.status = "⚠ editor failed: " + msg.Err.Error()
		prod.phase = ""
		return nil
	}
	raw, err := os.ReadFile(prod.payloadPath)
	if err != nil {
		m.status = "⚠ could not read payload file: " + err.Error()
		prod.phase = ""
		return nil
	}
	// Strip the comment header we wrote; user body follows the blank line.
	body := stripProduceComments(string(raw))
	if strings.TrimSpace(body) == "" {
		m.status = "produce cancelled (empty body)"
		prod.phase = ""
		return nil
	}
	prod.payload = []byte(strings.TrimSpace(body))
	// Advance to partition-key prompt phase.
	prod.phase = "prompt"
	prod.promptFocused = true
	prod.partitionKeyPrompt.SetValue("")
	m.status = "partition key: "
	return prod.partitionKeyPrompt.Focus()
}

// handleKinesisProducePromptKey drives the partition-key prompt. enter confirms
// and fires PutRecord; esc cancels.
func (m *model) handleKinesisProducePromptKey(msg tea.KeyPressMsg) tea.Cmd {
	prod := &m.kinesisProduce
	if prod.phase != "prompt" {
		return nil
	}
	event, cmd := prod.partitionKeyPrompt.Update(msg)
	switch event.Kind {
	case tuiprompt.EventSubmit:
		pk := strings.TrimSpace(event.Text)
		if pk == "" {
			pk = "default"
		}
		prod.partitionKeyPrompt.Blur()
		prod.promptFocused = false
		prod.phase = "putting"
		m.status = "putting record…"
		payload := prod.payload
		producer := prod.producer
		streamName := prod.streamName
		gen := prod.gen
		return tea.Batch(m.SetBusy(true), func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := producer.PutRecord(ctx, streamName, pk, payload)
			return kinesisProduceResultMsg{Gen: gen, Err: err}
		})
	case tuiprompt.EventCancel:
		prod.partitionKeyPrompt.Blur()
		prod.promptFocused = false
		prod.phase = ""
		m.status = "produce cancelled"
		return cmd
	}
	return cmd
}

// handleKinesisProduceResult lands the async PutRecord outcome.
func (m *model) handleKinesisProduceResult(msg kinesisProduceResultMsg) tea.Cmd {
	prod := &m.kinesisProduce
	if msg.Gen != prod.gen {
		return nil
	}
	prod.phase = ""
	prod.promptFocused = false
	cmd := m.SetBusy(false)
	if msg.Err != nil {
		m.status = "⚠ put record failed: " + msg.Err.Error()
	} else {
		m.status = "record sent to " + prod.streamName
	}
	return cmd
}

// kinesisProduceFocused reports whether the partition-key prompt currently
// owns text entry (suppresses single-char global bindings).
func (m *model) kinesisProduceFocused() bool {
	return m.kinesisProduce.promptFocused
}

// stripProduceComments removes leading '#' comment lines from a produce
// payload so users can write annotations without them ending up in the record.
func stripProduceComments(s string) string {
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

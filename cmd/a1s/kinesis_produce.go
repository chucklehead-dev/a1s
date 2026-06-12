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
	//   "editor"  = $EDITOR open (stale-close guarded by the editor flow's path)
	//   "prompt"  = inline partition-key prompt focused
	//   "putting" = PutRecord in flight
	phase string

	// editor is the shared $EDITOR round-trip (temp file, stale guard, strip,
	// cleanup — see editbuf.Flow).
	editor editbuf.Flow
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
	prod.partitionKeyPrompt = tuiprompt.New()
	prod.partitionKeyPrompt.SetValue("")
	prod.promptFocused = false

	// Write a blank template; content is freeform (JSON, plaintext).
	template := fmt.Sprintf("# Record body for stream: %s\n# Delete this comment before saving.\n", src.StreamName)
	cmd, err := prod.editor.Open("kinesis-produce", template, func(path string, execErr error) tea.Msg {
		return kinesisProduceEditorClosedMsg{Path: path, Err: execErr}
	})
	if err != nil {
		m.status = "⚠ could not create temp file: " + err.Error()
		prod.phase = ""
		return nil
	}
	m.status = ""
	return cmd
}

// handleKinesisProduceEditorClosed processes the $EDITOR exit for the produce
// flow. Path-mismatch closes are dropped (stale guard, owned by the shared
// flow). On a valid close the body has its comment header stripped; an empty
// body cancels the flow. The temp file is removed on every matched outcome.
func (m *model) handleKinesisProduceEditorClosed(msg kinesisProduceEditorClosedMsg) tea.Cmd {
	prod := &m.kinesisProduce
	if prod.phase != "editor" {
		return nil
	}
	res := prod.editor.Close(msg.Path, msg.Err, editbuf.StripCommentHeader)
	switch res.Kind {
	case editbuf.ResultStale:
		return nil
	case editbuf.ResultEditorErr:
		m.status = "⚠ editor failed: " + res.Err.Error()
		prod.phase = ""
		return nil
	case editbuf.ResultReadErr:
		m.status = "⚠ could not read payload file: " + res.Err.Error()
		prod.phase = ""
		return nil
	case editbuf.ResultEmpty:
		m.status = "produce cancelled (empty body)"
		prod.phase = ""
		return nil
	}
	prod.payload = []byte(strings.TrimSpace(res.Body))
	// Advance to partition-key prompt phase.
	prod.phase = "prompt"
	prod.promptFocused = true
	prod.partitionKeyPrompt.SetValue("")
	m.status = "partition key: "
	return prod.partitionKeyPrompt.Focus()
}

// MaxKinesisRecordBytes is the Kinesis PutRecord data cap (1 MiB). File-produce
// validates against it before the AWS call so an oversize file fails with a
// clear status rather than an opaque API error.
const MaxKinesisRecordBytes = 1024 * 1024

// produceKinesisFromFile is the U produce-from-file arm: read the picked file,
// validate its size, resolve the active stream's producer, and advance straight
// to the partition-key prompt (no $EDITOR). The read-only gate already fired
// before the picker opened. A read/size error surfaces as status — no reopen.
func (m *model) produceKinesisFromFile(path string) tea.Cmd {
	src, ok := m.streams.Pane.Source.(*streams.KinesisSource)
	if !ok || src == nil {
		m.status = "⚠ kinesis stream is no longer open"
		return nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		m.status = "⚠ could not read file: " + err.Error()
		return nil
	}
	if len(body) == 0 {
		m.status = "⚠ file is empty — nothing to produce"
		return nil
	}
	if len(body) > MaxKinesisRecordBytes {
		m.status = "⚠ file exceeds the 1 MiB Kinesis record limit"
		return nil
	}
	prod := &m.kinesisProduce
	prod.gen++
	prod.streamName = src.StreamName
	prod.producer = src.Client
	prod.payload = body
	prod.partitionKeyPrompt = tuiprompt.New()
	prod.partitionKeyPrompt.SetValue("")
	prod.phase = "prompt"
	prod.promptFocused = true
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

package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type commandHarness struct {
	t       *testing.T
	timeout time.Duration
	limit   int
	seen    []tea.Msg
	ignore  func(tea.Msg) bool
}

func newCommandHarness(t *testing.T) *commandHarness {
	t.Helper()
	return &commandHarness{
		t:       t,
		timeout: 25 * time.Millisecond,
		limit:   128,
		ignore: func(msg tea.Msg) bool {
			// Spinner/cursor messages are visual noise for command-flow tests.
			return strings.Contains(fmt.Sprintf("%T", msg), "spinner.") ||
				strings.Contains(fmt.Sprintf("%T", msg), "cursor.")
		},
	}
}

func (h *commandHarness) drive(m model, cmd tea.Cmd) model {
	h.t.Helper()
	cmds := []tea.Cmd{cmd}
	for steps := 0; len(cmds) > 0 && steps < h.limit; steps++ {
		nextCmd := cmds[0]
		cmds = cmds[1:]
		if nextCmd == nil {
			continue
		}
		msg, ok := h.runCmd(nextCmd)
		if !ok || msg == nil {
			continue
		}
		if nested, ok := commandMsgCommands(msg); ok {
			cmds = append(cmds, nested...)
			continue
		}
		h.seen = append(h.seen, msg)
		if h.ignore != nil && h.ignore(msg) {
			continue
		}
		next, returned := m.Update(msg)
		m = next.(model)
		if returned != nil {
			cmds = append(cmds, returned)
		}
	}
	if len(cmds) > 0 {
		h.t.Fatalf("command harness stopped after %d steps with %d commands still queued", h.limit, len(cmds))
	}
	return m
}

func (h *commandHarness) runCmd(cmd tea.Cmd) (tea.Msg, bool) {
	h.t.Helper()
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		return msg, true
	case <-time.After(h.timeout):
		return nil, false
	}
}

func commandMsgCommands(msg tea.Msg) ([]tea.Cmd, bool) {
	if batch, ok := msg.(tea.BatchMsg); ok {
		return []tea.Cmd(batch), true
	}
	// tea.Sequence returns an unexported sequenceMsg. Recognize it structurally so
	// command-flow tests can drain both Bubble Tea command collection forms.
	if !strings.HasSuffix(fmt.Sprintf("%T", msg), ".sequenceMsg") {
		return nil, false
	}
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice {
		return nil, false
	}
	cmds := make([]tea.Cmd, 0, v.Len())
	for i := 0; i < v.Len(); i++ {
		el := v.Index(i)
		if !el.CanInterface() {
			return nil, false
		}
		cmd, ok := el.Interface().(tea.Cmd)
		if !ok {
			return nil, false
		}
		cmds = append(cmds, cmd)
	}
	return cmds, true
}

type harnessProbeMsg string

func TestCommandHarnessDrainsBatchAndSequence(t *testing.T) {
	m := newTestModel(t)
	h := newCommandHarness(t)
	cmd := tea.Batch(
		func() tea.Msg { return harnessProbeMsg("batch") },
		tea.Sequence(
			func() tea.Msg { return harnessProbeMsg("seq-a") },
			func() tea.Msg { return harnessProbeMsg("seq-b") },
		),
	)
	_ = h.drive(m, cmd)

	var got []harnessProbeMsg
	for _, msg := range h.seen {
		if p, ok := msg.(harnessProbeMsg); ok {
			got = append(got, p)
		}
	}
	want := []harnessProbeMsg{"batch", "seq-a", "seq-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
}

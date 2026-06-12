package sqs

// screen_poll_update.go holds the key-dispatch handlers for the results and
// confirm sub-states, plus the produce (SendMessage) opener, the help-binding
// report, and the test/build helpers (SetFormValue, buildPollForm, ExtractFIFOMeta).
// Moved here from screen_poll.go to keep each file within the project's
// 500-line structural budget.

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

func (c *Component) updateResults(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	if s.ConfirmKind != ConfirmNone {
		return c.updateConfirm(h, msg)
	}
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	ks := km.String()
	switch {
	case ks == "esc":
		c.ClosePoll(h)
	case key.Matches(km, c.Session.Keys.Save):
		// Save the selected message body to a local file (ctrl+s). A read
		// action — no read-only gate.
		return c.BeginSaveMessage(h)
	case ks == "up", ks == "k":
		if s.selected > 0 {
			s.selected--
		}
	case ks == "down", ks == "j":
		if s.selected < len(s.Messages)-1 {
			s.selected++
		}
	case ks == "x":
		// Consume (delete) — confirm-gated; blocked in read-only mode.
		if h.ReadOnly() {
			h.SetStatus("read-only mode: consume disabled")
			return nil
		}
		if len(s.Messages) == 0 {
			return nil
		}
		s.ConfirmKind = ConfirmConsume
		s.confirmMsgIdx = s.selected
	case key.Matches(km, c.Session.Keys.Produce):
		// Produce (SendMessage) — open $EDITOR; blocked in read-only mode. The
		// rebindable produce binding (default '+') is the unified produce
		// hotkey; consume stays on 'x', redrive on 'r'.
		if h.ReadOnly() {
			h.SetStatus("read-only mode: produce disabled")
			return nil
		}
		return c.openProduce(h)
	case ks == "r":
		// DLQ redrive — confirm-gated; blocked in read-only mode. Only
		// meaningful if this is a DLQ (sourceARN known). Document side-effect.
		if h.ReadOnly() {
			h.SetStatus("read-only mode: redrive disabled")
			return nil
		}
		if s.QueueARN == "" {
			h.SetStatus("SQS redrive: queue ARN not available (redrive skipped)")
			return nil
		}
		s.ConfirmKind = ConfirmRedrive
	}
	return nil
}

func (c *Component) updateConfirm(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "y", "enter":
		switch s.ConfirmKind {
		case ConfirmConsume:
			m := s.Messages[s.confirmMsgIdx]
			s.ConfirmKind = ConfirmNone
			return tea.Batch(
				h.SetBusy(true),
				ConsumeCmd(c.Session.Consumer, s.Gen, s.QueueURL, m.ReceiptHandle, m.MessageID),
			)
		case ConfirmRedrive:
			arn := s.QueueARN
			s.ConfirmKind = ConfirmNone
			return tea.Batch(
				h.SetBusy(true),
				RedriveCmd(c.Session.Redriver, s.Gen, arn),
			)
		}
	case "n", "esc":
		s.ConfirmKind = ConfirmNone
		h.SetStatus("SQS: cancelled")
	}
	return nil
}

func (c *Component) openProduce(h Host) tea.Cmd {
	s := &c.Poll
	stub := "# SQS message body\n"
	if s.IsFIFO {
		stub = "# FIFO queue: add metadata as comments before the body.\n" +
			"# GroupID: <message-group-id>  (required for FIFO)\n" +
			"# DedupID: <dedup-id>           (optional; empty = content-based)\n\n"
	}
	cmd, err := s.editor.Open("sqs-produce", stub, func(path string, execErr error) tea.Msg {
		return EditorClosedMsg{Path: path, Err: execErr}
	})
	if err != nil {
		h.SetStatus("SQS produce: could not create temp file — " + err.Error())
		return nil
	}
	s.Phase = PhaseProduce
	return cmd
}

// HelpBindings reports the surface's live key help for the footer.
func (c *Component) HelpBindings() []key.Binding {
	s := &c.Poll
	switch s.Phase {
	case PhaseForm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "poll")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhasePoll:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhaseResults:
		if s.ConfirmKind != ConfirmNone {
			return []key.Binding{
				key.NewBinding(key.WithKeys("y"), key.WithHelp("y/enter", "confirm")),
				key.NewBinding(key.WithKeys("n"), key.WithHelp("n/esc", "cancel")),
			}
		}
		bindings := []key.Binding{
			key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
			key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
			// The rebindable produce binding (default '+'): keys and help hint
			// follow a config rebind instead of advertising a stale literal.
			c.Session.Keys.Produce,
			// U = send from a picked file (cross-mode upload key); the rebindable
			// save binding saves the selected body to a file.
			key.NewBinding(key.WithKeys("U"), key.WithHelp("shift+u", "from file")),
			saveHelpBinding(c.Session.Keys.Save),
			key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "consume")),
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "redrive")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
		return bindings
	case PhaseSavePath, PhaseFIFOGroup:
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "confirm")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	}
	return nil
}

// saveHelpBinding renders the save action's footer hint with the verb "save
// body" (the rebindable Save binding's keys/hint follow a config rebind).
func saveHelpBinding(save key.Binding) key.Binding {
	return key.NewBinding(
		key.WithKeys(save.Keys()...),
		key.WithHelp(save.Help().Key, "save body"),
	)
}

// SurfaceHelpRows returns the documented keys for the SQS poll surface for
// the fullscreen help screen. Catalog-style: returns the full in-modal key
// set regardless of current phase so the help screen documents the whole
// surface even when the modal is not open.
func SurfaceHelpRows(km appkeys.Map) []appkeys.HelpRow {
	produce := km.Produce.Help().Key // tracks a rebind
	return []appkeys.HelpRow{
		{Key: "enter", Desc: "submit poll", Note: "in the poll modal"},
		{Key: "x", Desc: "consume (delete) message"},
		{Key: produce, Desc: "produce a message"},
		{Key: km.Save.Help().Key, Desc: "save message body to a file"},
		{Key: "U", Desc: "send message from a file"},
		{Key: "r", Desc: "redrive DLQ to source"},
	}
}

// SetFormValue sets a form field value by name. Used in tests to pre-fill
// the poll form without simulating keyboard input.
func (s *PollScreen) SetFormValue(name, value string) {
	s.pollForm.SetValue(name, value)
}

// buildPollForm constructs the poll-parameter form with current defaults.
func buildPollForm(maxMessages, waitSeconds, visibilitySec int32) form.Model {
	visStr := ""
	if visibilitySec > 0 {
		visStr = strconv.Itoa(int(visibilitySec))
	}
	return form.New([]form.FieldSpec{
		{Name: "messages", Placeholder: fmt.Sprintf("max messages (1-10, default %d)", maxMessages)},
		{Name: "wait", Placeholder: fmt.Sprintf("wait seconds (0-20, default %d)", waitSeconds)},
		{Name: "visibility", Placeholder: visStr + " (visibility timeout seconds; default = queue setting)"},
	})
}

// ExtractFIFOMeta parses FIFO metadata comment lines from the body:
//
//	# GroupID: <id>
//	# DedupID: <id>  (optional)
//
// Returns (groupID, dedupID, body-without-meta-comments). Exported for testing.
func ExtractFIFOMeta(body string) (groupID, dedupID, cleanBody string) {
	lines := strings.Split(body, "\n")
	var rest []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "# GroupID:"); ok {
			groupID = strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "# DedupID:"); ok {
			dedupID = strings.TrimSpace(after)
			continue
		}
		rest = append(rest, line)
	}
	cleanBody = strings.TrimSpace(strings.Join(rest, "\n"))
	return groupID, dedupID, cleanBody
}

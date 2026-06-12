package sqs

// save.go — feature (e): save the selected message body to a local file
// (ctrl+s, a READ action, no read-only gate) and send a message whose body
// comes from a picked local file (U, a MUTATION, read-only-gated app-side
// before the picker opens). The save path prompt and the FIFO group-id prompt
// for file-produce are inline single-line prompts on the poll surface; the
// file read and the picker overlay are app effects (the picker is the shared
// overlayFilePicker, model file_picker.go).

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// MaxMessageBytes is the SQS SendMessage body cap (256 KiB). File-produce
// validates against it before the AWS call so an oversize file fails with a
// clear status instead of an opaque API error.
const MaxMessageBytes = 256 * 1024

// BeginSaveMessage opens the save-path prompt for the selected message body
// (ctrl+s). Save is a read action: no read-only gate. With no selected message
// it sets a status and stays in results.
func (c *Component) BeginSaveMessage(h Host) tea.Cmd {
	s := &c.Poll
	sel := s.SelectedMessage()
	if sel == nil {
		h.SetStatus("⚠ select a message to save")
		return nil
	}
	s.saveBody = sel.Body
	s.Phase = PhaseSavePath
	s.savePrompt.SetValue(defaultSaveName(sel.MessageID))
	h.SetStatus("save message body to path:")
	return s.savePrompt.Focus()
}

// defaultSaveName builds a default filename for a saved message body from its
// id, slugged and suffixed .txt.
func defaultSaveName(messageID string) string {
	return "sqs-message-" + editbuf.SaveSlug(messageID) + ".txt"
}

// updateSavePath drives the save-path prompt: enter writes the captured body
// to the typed path; esc cancels back to results.
func (c *Component) updateSavePath(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	event, cmd := s.savePrompt.Update(km)
	switch event.Kind {
	case tuiprompt.EventSubmit:
		path := strings.TrimSpace(event.Text)
		s.savePrompt.Blur()
		s.Phase = PhaseResults
		if path == "" {
			h.SetStatus("save cancelled (no path)")
			return nil
		}
		if err := editbuf.WriteNewFile(path, []byte(s.saveBody)); err != nil {
			h.SetStatus("⚠ save failed: " + err.Error())
			return nil
		}
		h.SetStatus("message body saved to " + path)
		return nil
	case tuiprompt.EventCancel:
		s.savePrompt.Blur()
		s.Phase = PhaseResults
		h.SetStatus("save cancelled")
		return cmd
	}
	return cmd
}

// SendFromFile sends a message whose body is the bytes of the picked file.
// Called by the app after the shared filepicker selects a path (the read-only
// gate already fired app-side before the picker opened). For FIFO queues a
// MessageGroupId is required; this opens an inline group-id prompt phase. The
// 256 KiB cap is validated before the prompt/send.
func (c *Component) SendFromFile(h Host, body []byte) tea.Cmd {
	s := &c.Poll
	if len(body) == 0 {
		h.SetStatus("⚠ file is empty — nothing to send")
		return nil
	}
	if len(body) > MaxMessageBytes {
		h.SetStatus("⚠ file exceeds the 256 KiB SQS message limit")
		return nil
	}
	if s.IsFIFO {
		s.fileBody = string(body)
		s.Phase = PhaseFIFOGroup
		s.savePrompt.SetValue("")
		h.SetStatus("FIFO MessageGroupId (required):")
		return s.savePrompt.Focus()
	}
	return tea.Batch(
		h.SetBusy(true),
		SendCmd(c.Session.Sender, s.Gen, s.QueueURL, string(body), "", ""),
	)
}

// updateFIFOGroup drives the inline FIFO MessageGroupId prompt for file-produce
// on a FIFO queue: enter sends the captured file body with the typed group id
// (a blank group id keeps the prompt open since FIFO requires one); esc cancels.
func (c *Component) updateFIFOGroup(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	event, cmd := s.savePrompt.Update(km)
	switch event.Kind {
	case tuiprompt.EventSubmit:
		groupID := strings.TrimSpace(event.Text)
		if groupID == "" {
			h.SetStatus("⚠ FIFO MessageGroupId is required")
			return cmd
		}
		body := s.fileBody
		s.fileBody = ""
		s.savePrompt.Blur()
		s.Phase = PhaseResults
		return tea.Batch(
			h.SetBusy(true),
			SendCmd(c.Session.Sender, s.Gen, s.QueueURL, body, groupID, ""),
		)
	case tuiprompt.EventCancel:
		s.fileBody = ""
		s.savePrompt.Blur()
		s.Phase = PhaseResults
		h.SetStatus("produce-from-file cancelled")
		return cmd
	}
	return cmd
}

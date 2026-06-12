package streams

// save.go — feature (e): the event-stream pane's ctrl+s save. Two shapes,
// branched on the pane kind:
//
//   - Kinesis: save the SELECTED record body (the event Detail) verbatim to a
//     file. A Kinesis pane row IS one record, so "save selected record body"
//     is the natural action.
//   - every other kind (the event-stream pane proper — trail / :changes / logs
//     / executions): save the VISIBLE events as JSONL, one event per line. Each
//     line is a JSON object {timestamp, actor, summary, detail}; detail is the
//     event's raw document (the CloudTrail event JSON or the full log message).
//     JSONL is the same serialization the resource-list export uses, so the
//     output drops straight into the same tooling.
//
// The save is a READ action: a path prompt then an os.WriteFile, no AWS call,
// no read-only gate. The prompt reuses the pane's inline single-line prompt
// shape (the filter prompt's machinery); the write goes through
// editbuf.WriteNewFile (O_EXCL) so a save never clobbers an existing file.

import (
	"encoding/json"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// savedEvent is the JSONL line shape for an event-stream save.
type savedEvent struct {
	Timestamp string `json:"timestamp"`
	Actor     string `json:"actor,omitempty"`
	Summary   string `json:"summary"`
	Detail    string `json:"detail,omitempty"`
}

// SaveActive reports whether the inline save-path prompt is open.
func (s *PaneScreen) SaveActive() bool { return s.SaveEntry }

// SaveFocused reports whether the save-path prompt captures text entry (the
// overlay registry's filterActive: global single-char keys must reach it).
func (s *PaneScreen) SaveFocused() bool {
	return s.SaveEntry && s.savePrompt.Focused()
}

// openSaveEntry opens the save-path prompt seeded with a default filename for
// the pane kind. Nothing to save (no events) sets a status via the caller.
func (s *PaneScreen) openSaveEntry() tea.Cmd {
	if len(s.Events) == 0 {
		return nil
	}
	if s.Kind == KindKinesis && (s.Tbl.Cursor() < 0 || s.Tbl.Cursor() >= len(s.Events)) {
		return nil
	}
	s.SaveEntry = true
	s.savePrompt.SetValue(s.defaultSaveName())
	return s.savePrompt.Focus()
}

// defaultSaveName derives the seeded save filename from the pane kind and target.
func (s *PaneScreen) defaultSaveName() string {
	slug := editbuf.SaveSlug(s.Target)
	if s.Kind == KindKinesis {
		return "kinesis-record-" + slug + ".txt"
	}
	return "events-" + s.Kind.String() + "-" + slug + ".jsonl"
}

// updateSaveEntry drives the save-path prompt: enter writes the payload to the
// typed path; esc cancels.
func (c *Component) updateSaveEntry(h Host, msg tea.KeyPressMsg) tea.Cmd {
	s := &c.Pane
	event, cmd := s.savePrompt.Update(msg)
	switch event.Kind {
	case tuiprompt.EventSubmit:
		path := strings.TrimSpace(event.Text)
		s.SaveEntry = false
		s.savePrompt.Blur()
		if path == "" {
			h.SetStatus("save cancelled (no path)")
			return cmd
		}
		body, label := s.savePayload()
		if err := editbuf.WriteNewFile(path, body); err != nil {
			h.SetStatus("⚠ save failed: " + err.Error())
			return cmd
		}
		h.SetStatus(label + " saved to " + path)
		return cmd
	case tuiprompt.EventCancel:
		s.SaveEntry = false
		s.savePrompt.Blur()
		h.SetStatus("save cancelled")
		return cmd
	}
	return cmd
}

// savePayload builds the bytes to write and a human label: the selected record
// body for Kinesis, JSONL of the visible events otherwise.
func (s *PaneScreen) savePayload() (body []byte, label string) {
	if s.Kind == KindKinesis {
		i := s.Tbl.Cursor()
		if i >= 0 && i < len(s.Events) {
			return []byte(s.Events[i].Detail), "record body"
		}
		return nil, "record body"
	}
	return SerializeEventsJSONL(s.Events), pluralEvents(len(s.Events))
}

func pluralEvents(n int) string {
	if n == 1 {
		return "1 event"
	}
	return itoa(n) + " events"
}

// SerializeEventsJSONL renders events as JSONL, one event per line, in the
// pane's display order. Exported for testing.
func SerializeEventsJSONL(events []StreamEvent) []byte {
	var b strings.Builder
	for _, e := range events {
		line, err := json.Marshal(savedEvent{
			Timestamp: e.Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00"),
			Actor:     e.Actor,
			Summary:   e.Summary,
			Detail:    e.Detail,
		})
		if err != nil {
			continue
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

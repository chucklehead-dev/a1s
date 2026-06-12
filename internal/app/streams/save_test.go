package streams

// Tests for feature (e): the event-stream pane's ctrl+s save — the selected
// record body for Kinesis, and JSONL of the visible events for the
// trail/logs/sfn event panes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
)

// nullHost is a no-op streams.Host for pane tests.
type nullHost struct{ status string }

func (h *nullHost) SetStatus(s string)   { h.status = s }
func (h *nullHost) SetBusy(bool) tea.Cmd { return nil }
func (h *nullHost) CloseStreamOverlay()  {}

func sampleEvents() []StreamEvent {
	t0 := time.Date(2026, 6, 10, 9, 30, 0, 0, time.UTC)
	return []StreamEvent{
		{ID: "1", Timestamp: t0, Actor: "alice", Summary: "RunInstances", Detail: `{"eventName":"RunInstances"}`},
		{ID: "2", Timestamp: t0.Add(time.Minute), Actor: "bob", Summary: "StopInstances", Detail: `{"eventName":"StopInstances"}`},
	}
}

func TestSerializeEventsJSONLOneLinePerEvent(t *testing.T) {
	out := SerializeEventsJSONL(sampleEvents())
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSONL lines, got %d: %q", len(lines), out)
	}
	var first savedEvent
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("line 1 is not valid JSON: %v", err)
	}
	if first.Actor != "alice" || first.Summary != "RunInstances" {
		t.Errorf("first line did not carry the event fields: %+v", first)
	}
}

func TestPaneSaveTrailWritesVisibleEventsJSONL(t *testing.T) {
	c := New(Options{Keys: keys.Default()})
	c.Pane = NewPaneScreen()
	c.Pane.Kind = KindTrail
	c.Pane.Target = "ec2"
	c.Pane.Events = sampleEvents()
	c.Pane.rebuildRows()
	h := &nullHost{}

	dir := t.TempDir()
	t.Chdir(dir)

	// ctrl+s opens the save prompt; enter accepts the prefilled default name.
	c.UpdatePane(h, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if !c.Pane.SaveActive() {
		t.Fatalf("ctrl+s should open the save prompt (status %q)", h.status)
	}
	c.UpdatePane(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	matches, _ := filepath.Glob(filepath.Join(dir, "events-history-*.jsonl"))
	if len(matches) != 1 {
		t.Fatalf("expected one events file, got %v (status %q)", matches, h.status)
	}
	raw, _ := os.ReadFile(matches[0])
	if n := strings.Count(strings.TrimRight(string(raw), "\n"), "\n") + 1; n != 2 {
		t.Errorf("expected 2 event lines saved, got %d", n)
	}
}

func TestPaneSaveKinesisWritesSelectedRecordBody(t *testing.T) {
	c := New(Options{Keys: keys.Default()})
	c.Pane = NewPaneScreen()
	c.Pane.Kind = KindKinesis
	c.Pane.Target = "my-stream"
	c.Pane.Events = []StreamEvent{
		{ID: "a", Timestamp: time.Now(), Actor: "pk1", Summary: "rec one", Detail: "RECORD-ONE-BODY"},
		{ID: "b", Timestamp: time.Now(), Actor: "pk2", Summary: "rec two", Detail: "RECORD-TWO-BODY"},
	}
	c.Pane.rebuildRows()
	h := &nullHost{}

	dir := t.TempDir()
	t.Chdir(dir)

	// Move to the second record, then save it.
	c.Pane.Tbl.SetCursor(1)
	c.UpdatePane(h, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	c.UpdatePane(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	matches, _ := filepath.Glob(filepath.Join(dir, "kinesis-record-*.txt"))
	if len(matches) != 1 {
		t.Fatalf("expected one record file, got %v (status %q)", matches, h.status)
	}
	got, _ := os.ReadFile(matches[0])
	if string(got) != "RECORD-TWO-BODY" {
		t.Fatalf("saved the wrong record body: %q, want the SELECTED row", got)
	}
}

func TestPaneSaveRefusesOverwrite(t *testing.T) {
	c := New(Options{Keys: keys.Default()})
	c.Pane = NewPaneScreen()
	c.Pane.Kind = KindTrail
	c.Pane.Target = "ec2"
	c.Pane.Events = sampleEvents()
	c.Pane.rebuildRows()
	h := &nullHost{}

	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("events-history-ec2.jsonl", []byte("KEEP"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	c.UpdatePane(h, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	c.UpdatePane(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	if got, _ := os.ReadFile("events-history-ec2.jsonl"); string(got) != "KEEP" {
		t.Fatalf("existing file was clobbered: %q", got)
	}
	if !strings.Contains(strings.ToLower(h.status), "fail") {
		t.Errorf("overwrite should report failure, got %q", h.status)
	}
}

func TestPaneSaveNothingWhenNoEvents(t *testing.T) {
	c := New(Options{Keys: keys.Default()})
	c.Pane = NewPaneScreen()
	c.Pane.Kind = KindTrail
	h := &nullHost{}
	c.UpdatePane(h, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if c.Pane.SaveActive() {
		t.Error("ctrl+s with no events must not open the save prompt")
	}
	if !strings.Contains(strings.ToLower(h.status), "nothing") {
		t.Errorf("empty pane save should report nothing to save, got %q", h.status)
	}
}

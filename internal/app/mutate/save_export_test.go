package mutate

// Package-boundary tests for the save/export flow, driven through the
// fakeHost seam: the open gates, the path/mode form, the large-export
// warning, the shown-columns export, and the all-properties job's
// cache/stream lifecycle. Root-model integration coverage stays in cmd/a1s.

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

func enterKey() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyEnter} }
func escKey() tea.KeyPressMsg   { return tea.KeyPressMsg{Code: tea.KeyEscape} }
func tabKey() tea.KeyPressMsg   { return tea.KeyPressMsg{Code: tea.KeyTab} }
func exportSpaceKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
}

const exportTestScopeKey = "test-scope"

// newExportComponent builds a Component whose bulk-warning threshold is
// explicit — the zero threshold would warn on every export.
func newExportComponent(warnThreshold int) *Component {
	c := New(Options{BulkWarnings: config.BulkWarningConfig{
		InitialThreshold:    warnThreshold,
		ThresholdMultiplier: 10,
	}})
	return &c
}

// newExportHost seeds the browse list with two rows and one selected column.
func newExportHost() *fakeHost {
	h := newFakeHost()
	h.surface = BodyList
	h.snap.Scope = browse.OpaqueScope(exportTestScopeKey)
	list := &h.browseComp.List
	list.IDs = []string{"id-a", "id-b"}
	list.ListProps = []string{`{"Name":"alpha"}`, `{"Name":"beta"}`}
	list.Cols = []string{"Name"}
	return h
}

func readJSONLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open export: %v", err)
	}
	defer f.Close()
	var out []map[string]any
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var row map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			t.Fatalf("parse export line %q: %v", scanner.Text(), err)
		}
		out = append(out, row)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan export: %v", err)
	}
	return out
}

func TestOpenSaveExportRequiresListSurface(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	h.surface = BodyDetail

	_ = c.OpenSaveExport(h)

	if len(h.opened) != 0 {
		t.Errorf("no overlay should open, got %v", h.opened)
	}
	if !strings.Contains(h.lastStatus(), "applies to the resource list") {
		t.Errorf("status = %q, want surface gate message", h.lastStatus())
	}
}

func TestOpenSaveExportRequiresLoadedRows(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	h.browseComp.List.IDs = nil

	_ = c.OpenSaveExport(h)

	if len(h.opened) != 0 {
		t.Errorf("no overlay should open, got %v", h.opened)
	}
	if !strings.Contains(h.lastStatus(), "no loaded resources") {
		t.Errorf("status = %q, want empty-list gate message", h.lastStatus())
	}
}

func TestOpenSaveExportSeedsTimestampedPath(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()

	_ = c.OpenSaveExport(h)

	if !h.openedOverlay(OverlaySaveExport) {
		t.Fatal("save/export overlay should open")
	}
	path := c.SaveExport.PathValue()
	if !strings.HasPrefix(path, "a1s-aws-s3-bucket-") || !strings.HasSuffix(path, ".jsonl") {
		t.Errorf("default path = %q, want a1s-aws-s3-bucket-<timestamp>.jsonl", path)
	}
	if !c.SaveExport.TextEntryFocused() {
		t.Error("path field should capture text entry after open")
	}
}

func TestSaveExportSubmitRequiresPath(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	_ = c.SaveExport.Open("")

	_ = c.UpdateSaveExport(h, enterKey())

	if !strings.Contains(h.lastStatus(), "export path is required") {
		t.Errorf("status = %q, want path-required warning", h.lastStatus())
	}
}

func TestSaveExportShownColumnsWritesJSONL(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	_ = c.SaveExport.Open(path)

	_ = c.UpdateSaveExport(h, enterKey())

	rows := readJSONLines(t, path)
	if len(rows) != 2 {
		t.Fatalf("exported %d rows, want 2", len(rows))
	}
	if rows[0]["Identifier"] != "id-a" || rows[0]["Name"] != "alpha" {
		t.Errorf("row 0 = %v, want id-a/alpha", rows[0])
	}
	if rows[1]["Identifier"] != "id-b" || rows[1]["Name"] != "beta" {
		t.Errorf("row 1 = %v, want id-b/beta", rows[1])
	}
	if h.closed != 1 {
		t.Errorf("overlay should close after export, closed = %d", h.closed)
	}
	if !strings.Contains(h.lastStatus(), "exported 2 rows to "+path) {
		t.Errorf("status = %q, want export summary", h.lastStatus())
	}
}

func TestSaveExportRefusesOverwrite(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	if err := os.WriteFile(path, []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = c.SaveExport.Open(path)

	_ = c.UpdateSaveExport(h, enterKey())

	if len(h.shownErrs) != 1 || !strings.Contains(h.shownErrs[0], "Export failed") {
		t.Errorf("shown errors = %v, want one export failure", h.shownErrs)
	}
	if h.closed != 0 {
		t.Error("overlay should stay open after a failed export")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "existing\n" {
		t.Errorf("existing file content overwritten: %q", string(data))
	}
}

func TestSaveExportWarnsAtThresholdThenContinues(t *testing.T) {
	c := newExportComponent(2) // both seeded rows meet the threshold
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	_ = c.SaveExport.Open(path)

	_ = c.UpdateSaveExport(h, enterKey())
	if !c.SaveExport.Warning {
		t.Fatal("submit at the threshold should show the warning")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("nothing should be written while the warning shows")
	}

	_ = c.UpdateSaveExport(h, exportSpaceKey())
	if !c.SaveExport.WarningDismissed {
		t.Error("space should toggle the dismiss checkbox")
	}

	_ = c.UpdateSaveExport(h, enterKey())
	if rows := readJSONLines(t, path); len(rows) != 2 {
		t.Errorf("exported %d rows after continuing, want 2", len(rows))
	}
	if c.SaveExport.Warning {
		t.Error("warning should clear after the export")
	}
	if h.closed != 1 {
		t.Errorf("overlay should close, closed = %d", h.closed)
	}
}

func TestSaveExportWarningEscCancels(t *testing.T) {
	c := newExportComponent(2)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	_ = c.SaveExport.Open(path)
	_ = c.UpdateSaveExport(h, enterKey()) // arm the warning

	_ = c.UpdateSaveExport(h, escKey())

	if h.closed != 1 {
		t.Errorf("esc should close the overlay, closed = %d", h.closed)
	}
	if !strings.Contains(h.lastStatus(), "export cancelled") {
		t.Errorf("status = %q, want cancellation notice", h.lastStatus())
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("nothing should be written after cancelling")
	}
}

// newExportFetcher returns a UI-free fetcher whose cache the tests pre-store.
func newExportFetcher() *fetch.Fetcher {
	return fetch.New(fetch.Config{DetailFetchers: 1, Burst: 1, RatePerSecond: 100, PageSize: 25})
}

func TestSaveExportAllPropertiesExportsFromCache(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	h.session.Fetch = newExportFetcher()
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-a", `{"Name":"alpha","Extra":"x"}`)
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-b", `{"Name":"beta","Extra":"y"}`)
	path := filepath.Join(t.TempDir(), "out.jsonl")
	_ = c.SaveExport.Open(path)

	_ = c.UpdateSaveExport(h, tabKey())
	if c.SaveExport.Mode != SaveExportAllProperties {
		t.Fatal("tab should switch to all-properties mode")
	}
	_ = c.UpdateSaveExport(h, enterKey())

	if c.SaveExport.Job.Active {
		t.Fatal("fully cached export should finish synchronously")
	}
	rows := readJSONLines(t, path)
	if len(rows) != 2 {
		t.Fatalf("exported %d rows, want 2", len(rows))
	}
	if rows[0]["Identifier"] != "id-a" || rows[0]["Extra"] != "x" {
		t.Errorf("row 0 = %v, want full id-a properties", rows[0])
	}
	if h.closed != 1 {
		t.Errorf("overlay should close, closed = %d", h.closed)
	}
	if !strings.Contains(h.lastStatus(), "exported 2 rows to "+path) {
		t.Errorf("status = %q, want export summary", h.lastStatus())
	}
}

func TestSaveExportAllPropertiesJobWaitsForMissingDetail(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	h.session.Fetch = newExportFetcher()
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-a", `{"Name":"alpha"}`)
	path := filepath.Join(t.TempDir(), "out.jsonl")

	cmd := c.StartAllPropertiesExportJob(h, path)

	if cmd == nil {
		t.Fatal("a job with missing details should return a wait command")
	}
	job := c.SaveExport.Job
	if !job.Active || job.DetailsRequired != 1 || job.Written != 1 {
		t.Fatalf("job = %+v, want active with 1 pending and row 0 written", job)
	}
	if !c.ExportJobActive() {
		t.Error("ExportJobActive should report the running job")
	}

	// The missing detail streams in: cache it, then deliver the ready signal.
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-b", `{"Name":"beta"}`)
	ref := browse.Ref{Scope: h.snap.Scope, Identifier: "id-b"}
	c.HandleExportDetailReady(h, browse.DetailReadyMsg{Identifier: "id-b"}, ref)

	if c.SaveExport.Job.Active {
		t.Fatal("job should finish once the last detail lands")
	}
	if rows := readJSONLines(t, path); len(rows) != 2 {
		t.Errorf("exported %d rows, want 2", len(rows))
	}
	if h.closed != 1 {
		t.Errorf("overlay should close, closed = %d", h.closed)
	}
}

func TestSaveExportJobDetailFailureClosesWithError(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	h.session.Fetch = newExportFetcher()
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-a", `{"Name":"alpha"}`)
	path := filepath.Join(t.TempDir(), "out.jsonl")
	_ = c.StartAllPropertiesExportJob(h, path)

	ref := browse.Ref{Scope: h.snap.Scope, Identifier: "id-b"}
	c.HandleExportDetailReady(h, browse.DetailReadyMsg{Identifier: "id-b", Err: errors.New("AccessDenied")}, ref)

	if c.SaveExport.Job.Active {
		t.Error("job should stop on a pending detail's failure")
	}
	if len(h.shownErrs) != 1 || !strings.Contains(h.shownErrs[0], "Export failed") {
		t.Errorf("shown errors = %v, want one export failure", h.shownErrs)
	}
	if h.closed != 1 {
		t.Errorf("overlay should close on failure, closed = %d", h.closed)
	}
}

func TestSaveExportIgnoresNonEscKeysWhileJobRuns(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	liveExportJob(t, c, h, path)
	closedBefore := h.closed

	for _, msg := range []tea.KeyPressMsg{enterKey(), tabKey(), exportSpaceKey()} {
		if cmd := c.UpdateSaveExport(h, msg); cmd != nil {
			t.Errorf("%v should be ignored while the job runs", msg)
		}
	}
	if h.closed != closedBefore || !c.SaveExport.Job.Active {
		t.Error("a running job must only be cancelled by esc")
	}
}

func TestSaveExportEscCancelsRunningJob(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	liveExportJob(t, c, h, path) // id-b's detail is still outstanding

	_ = c.UpdateSaveExport(h, escKey())

	if c.SaveExport.Job.Active {
		t.Error("esc should stop the running job")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("cancel should remove the partial output file")
	}
	if h.closed != 1 {
		t.Errorf("overlay should close on cancel, closed = %d", h.closed)
	}
	if h.lastBusy() {
		t.Error("cancel should clear busy")
	}
	if !strings.Contains(h.lastStatus(), "export cancelled; removed partial "+path) {
		t.Errorf("status = %q, want the cancellation notice", h.lastStatus())
	}

	// The old job's outstanding detail lands afterwards: a no-op — nothing
	// recreates the file, no error, no extra overlay teardown.
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-b", `{"Name":"beta"}`)
	c.HandleExportDetailReady(h, browse.DetailReadyMsg{Identifier: "id-b"},
		browse.Ref{Scope: h.snap.Scope, Identifier: "id-b"})
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("a stale detail-ready for the cancelled job must not write output")
	}
	if len(h.shownErrs) != 0 || h.closed != 1 {
		t.Errorf("stale detail-ready must be a no-op: errs=%v closed=%d", h.shownErrs, h.closed)
	}

	// A fresh export afterwards works (every detail is now cached, so it
	// finishes synchronously).
	if cmd := c.StartAllPropertiesExportJob(h, path); cmd != nil {
		t.Error("fully cached restart should finish synchronously")
	}
	if c.SaveExport.Job.Active {
		t.Error("restarted job should have completed")
	}
	if rows := readJSONLines(t, path); len(rows) != 2 {
		t.Errorf("restarted export wrote %d rows, want 2", len(rows))
	}
	if !strings.Contains(h.lastStatus(), "exported 2 rows to "+path) {
		t.Errorf("status = %q, want the fresh export's summary", h.lastStatus())
	}
}

func TestSaveExportHelpAdvertisesEscWhileJobRuns(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	liveExportJob(t, c, h, path)

	bindings := c.SaveExport.HelpBindings(h)
	if len(bindings) != 1 {
		t.Fatalf("bindings = %d, want the single esc cancel hint", len(bindings))
	}
	help := bindings[0].Help()
	if help.Key != "esc" || !strings.Contains(help.Desc, "cancel") {
		t.Errorf("help = %+v, want esc/cancel export", help)
	}
}

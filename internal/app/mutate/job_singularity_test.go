package mutate

// Spec-propagated tests (specs/a1s.allium): ExportJobTargetIsSingular and
// PrefetchJobTargetIsSingular — at most one live export job / prefetch fill,
// each targeting exactly one browse scope. The guards at the component seam:
//
//   - Export: StartAllPropertiesExportJob refuses to start while Job.Active
//     ("⚠ export already running") — regardless of path, the live job's file,
//     pending set, and overlay survive untouched and no second output file is
//     created. (Before this guard, a second start on a different path closed
//     the live job's file mid-stream and silently abandoned its partial
//     output; only the UI key routing made that unreachable.)
//   - Prefetch: there is no job object; singularity is the list's Loading
//     re-entry guard (one page in flight) plus the group/region split —
//     a group target never arms single-scope page filling (FillAll).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

// liveExportJob starts an all-properties export with id-a cached and id-b
// missing, leaving a job that is Active with one row written and one pending.
func liveExportJob(t *testing.T, c *Component, h *fakeHost, path string) {
	t.Helper()
	h.session.Fetch = newExportFetcher()
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-a", `{"Name":"alpha"}`)
	if cmd := c.StartAllPropertiesExportJob(h, path); cmd == nil {
		t.Fatal("job with a missing detail should return a wait command")
	}
	if job := c.SaveExport.Job; !job.Active || job.Written != 1 || len(job.Pending) != 1 {
		t.Fatalf("job = %+v, want active with 1 written and 1 pending", job)
	}
}

func TestExportJobSecondStartSamePathLeavesLiveJobIntact(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	path := filepath.Join(t.TempDir(), "out.jsonl")
	liveExportJob(t, c, h, path)
	before := c.SaveExport.Job
	closedBefore := h.closed

	// The Active guard refuses before the O_EXCL open is even attempted.
	if cmd := c.StartAllPropertiesExportJob(h, path); cmd != nil {
		t.Error("second start must be refused while a job runs")
	}

	after := c.SaveExport.Job
	if !after.Active || after.ID != before.ID || after.Path != before.Path ||
		after.Written != before.Written || len(after.Pending) != len(before.Pending) {
		t.Errorf("live job changed: before %+v after %+v", before, after)
	}
	if len(h.shownErrs) != 0 {
		t.Errorf("shown errors = %v, the guard refuses via status, not the error modal", h.shownErrs)
	}
	if !strings.Contains(h.lastStatus(), "export already running") {
		t.Errorf("status = %q, want the already-running notice", h.lastStatus())
	}
	if h.closed != closedBefore {
		t.Error("the live job's overlay must stay open")
	}

	// The surviving job still completes normally.
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-b", `{"Name":"beta"}`)
	c.HandleExportDetailReady(h, browse.DetailReadyMsg{Identifier: "id-b"},
		browse.Ref{Scope: h.snap.Scope, Identifier: "id-b"})
	if c.SaveExport.Job.Active {
		t.Fatal("the live job should finish once its pending detail lands")
	}
	if rows := readJSONLines(t, path); len(rows) != 2 {
		t.Errorf("surviving job exported %d rows, want 2", len(rows))
	}
}

// A second start on a DIFFERENT path used to silently abandon the live job —
// closeJob() closed its file mid-stream and left the partial output on disk
// with no error or status. The Active guard now refuses it outright: the live
// job survives untouched, no second file is created, and the refusal is
// surfaced in status.
func TestExportJobSecondStartDifferentPathIsRefused(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	first := filepath.Join(t.TempDir(), "first.jsonl")
	second := filepath.Join(t.TempDir(), "second.jsonl")
	liveExportJob(t, c, h, first)
	before := c.SaveExport.Job

	if cmd := c.StartAllPropertiesExportJob(h, second); cmd != nil {
		t.Error("second start must be refused while a job runs")
	}

	after := c.SaveExport.Job
	if !after.Active || after.ID != before.ID || after.Path != first ||
		after.Written != before.Written || len(after.Pending) != len(before.Pending) {
		t.Errorf("live job changed: before %+v after %+v", before, after)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("refused start must not create %s", second)
	}
	if !strings.Contains(h.lastStatus(), "export already running") {
		t.Errorf("status = %q, want the already-running notice", h.lastStatus())
	}
	if len(h.shownErrs) != 0 {
		t.Errorf("shown errors = %v, the guard refuses via status, not the error modal", h.shownErrs)
	}

	// The surviving job still completes normally onto its own path.
	h.session.Fetch.Store(exportTestScopeKey, h.snap.TypeName, "id-b", `{"Name":"beta"}`)
	c.HandleExportDetailReady(h, browse.DetailReadyMsg{Identifier: "id-b"},
		browse.Ref{Scope: h.snap.Scope, Identifier: "id-b"})
	if c.SaveExport.Job.Active {
		t.Fatal("the live job should finish once its pending detail lands")
	}
	if rows := readJSONLines(t, first); len(rows) != 2 {
		t.Errorf("surviving job exported %d rows, want 2", len(rows))
	}
}

func TestPrefetchAllSecondStartDoesNotRelaunchPaging(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost() // single (opaque) scope, 2 rows
	token := "next"
	h.browseComp.List.NextToken = &token
	list := &h.browseComp.List

	if cmd := c.StartPrefetchAll(h); cmd == nil {
		t.Fatal("first start should arm the fill and launch the next page")
	}
	if !list.FillAll || !list.Loading {
		t.Fatalf("FillAll=%v Loading=%v, want the live fill armed", list.FillAll, list.Loading)
	}

	// Second start while the page load is in flight: the Loading re-entry
	// guard keeps the fill singular — no duplicate page load, state intact.
	if cmd := c.StartPrefetchAll(h); cmd != nil {
		t.Error("second start must not launch a duplicate page load")
	}
	if !list.FillAll || !list.Loading {
		t.Errorf("FillAll=%v Loading=%v, second start must leave the live fill armed", list.FillAll, list.Loading)
	}
	if !strings.Contains(h.lastStatus(), "prefetch will continue after the current page load") {
		t.Errorf("status = %q, want the continue notice", h.lastStatus())
	}
}

func TestPrefetchAllGroupTargetNeverArmsSingleScopePaging(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	h.snap.Scope = browse.GroupScope("g1")
	h.browseComp.List.FillAll = true // pre-armed by an earlier single-scope browse

	_ = c.StartPrefetchAll(h)

	// PrefetchJobTargetIsSingular: a group-targeted prefetch goes through the
	// per-member fan-out, never the single-scope NextToken fill — even when
	// FillAll was left armed, the group start clears it.
	if h.browseComp.List.FillAll {
		t.Error("group prefetch must not arm single-scope page filling")
	}
	if !strings.Contains(h.lastStatus(), "prefetch queued for 2 loaded rows") {
		t.Errorf("status = %q, want the queued-rows notice", h.lastStatus())
	}
}

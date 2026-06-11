package mutate

// Spec-propagated tests (specs/a1s.allium): ExportJobTargetIsSingular and
// PrefetchJobTargetIsSingular — at most one live export job / prefetch fill,
// each targeting exactly one browse scope. These document the guards (and one
// gap) as they actually exist at the component seam:
//
//   - Export, second start on the SAME path: the O_EXCL open fails and the
//     live job is untouched — an accidental but effective guard.
//   - Export, second start on a DIFFERENT path: *** FINDING *** there is NO
//     component-level Active guard. startJob's unconditional closeJob() closes
//     the live job's file mid-stream and silently replaces the job; the first
//     export is abandoned as a partial file on disk with no error or status.
//     Today this is unreachable through the UI — the Save hotkey requires
//     overlay == none and UpdateSaveExport ignores every key while Job.Active
//     (TestSaveExportIgnoresKeysWhileJobRuns) — so the test below pins
//     CURRENT component behavior rather than a desired guard.
//   - Prefetch: there is no job object; singularity is the list's Loading
//     re-entry guard (one page in flight) plus the group/region split —
//     a group target never arms single-scope page filling (FillAll).

import (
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

	// Same path: the job's own output file makes the O_EXCL create fail.
	if cmd := c.StartAllPropertiesExportJob(h, path); cmd != nil {
		t.Error("second start on the same path should fail before starting a job")
	}

	after := c.SaveExport.Job
	if !after.Active || after.ID != before.ID || after.Path != before.Path ||
		after.Written != before.Written || len(after.Pending) != len(before.Pending) {
		t.Errorf("live job changed: before %+v after %+v", before, after)
	}
	if len(h.shownErrs) != 1 || !strings.Contains(h.shownErrs[0], "Export failed") {
		t.Errorf("shown errors = %v, want the failed second start", h.shownErrs)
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

// *** FINDING (current behavior, not desired): StartAllPropertiesExportJob
// has no Active guard. A second start on a DIFFERENT path silently abandons
// the live job — closeJob() closes its file mid-stream, the partial output
// stays on disk, no error or status mentions it — and replaces the job. The
// UI key routing is the only thing preventing this today. If a guard is ever
// added (e.g. refuse to start while Job.Active), update this test to assert
// the refusal instead.
func TestExportJobSecondStartDifferentPathReplacesLiveJob(t *testing.T) {
	c := newExportComponent(1000)
	h := newExportHost()
	first := filepath.Join(t.TempDir(), "first.jsonl")
	second := filepath.Join(t.TempDir(), "second.jsonl")
	liveExportJob(t, c, h, first)
	firstID := c.SaveExport.Job.ID
	errsBefore := len(h.shownErrs)

	_ = c.StartAllPropertiesExportJob(h, second)

	job := c.SaveExport.Job
	if !job.Active || job.Path != second || job.ID != firstID+1 {
		t.Errorf("job = %+v, want the replacement job on %s", job, second)
	}
	// The first export is left behind as a partial file: row 0 was written
	// before the takeover, row 1 never arrives.
	if rows := readJSONLines(t, first); len(rows) != 1 {
		t.Errorf("abandoned export holds %d rows, want the 1 partial row", len(rows))
	}
	// And nothing surfaced the abandonment.
	if len(h.shownErrs) != errsBefore {
		t.Errorf("shown errors = %v, current behavior surfaces nothing for the abandoned job", h.shownErrs)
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

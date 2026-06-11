package mutate

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// OpenSaveExport opens the save/export form over the resource list.
func (c *Component) OpenSaveExport(h Host) tea.Cmd {
	if h.BodySurface() != BodyList {
		h.SetStatus("⚠ save/export applies to the resource list")
		return nil
	}
	if len(h.Browse().List.IDs) == 0 {
		h.SetStatus("⚠ no loaded resources to export")
		return nil
	}
	h.OpenOverlay(OverlaySaveExport)
	h.SetStatus("")
	return c.SaveExport.Open(defaultExportPath(h.Snapshot().TypeName, time.Now()))
}

func defaultExportPath(typeName string, t time.Time) string {
	return "a1s-" + ExportSlug(typeName) + "-" + t.Format("20060102-150405") + ".jsonl"
}

// ExportSlug lowercases and dash-joins a name for filenames and aliases
// (shared with the context cluster's alias generation).
func ExportSlug(typeName string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(typeName) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "resources"
	}
	return out
}

func (c *Component) ExportShownColumnsJSONL(h Host, path string) (int, error) {
	if h.BodySurface() != BodyList {
		return 0, fmt.Errorf("save/export applies to the resource list")
	}
	list := &h.Browse().List
	columns := list.ExportColumns()
	if len(columns) == 0 || len(list.IDs) == 0 {
		return 0, fmt.Errorf("no loaded resources to export")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for i := range list.IDs {
		if err := enc.Encode(exportRowObject(columns, list.ExportRow(h, i))); err != nil {
			return i, err
		}
	}
	return len(list.IDs), nil
}

func (c *Component) exportAllPropertiesMissingRefs(h Host) []browse.Ref {
	list := &h.Browse().List
	if h.BodySurface() != BodyList || len(list.IDs) == 0 {
		return nil
	}
	missing := make([]browse.Ref, 0, len(list.IDs))
	for i := range list.IDs {
		ref := browse.Ref{
			Scope:      list.ScopeAt(h, i),
			Identifier: list.IDs[i],
		}
		if !c.exportDetailCached(h, ref) {
			missing = append(missing, ref.WithScopeFallback(h.Snapshot().Scope))
		}
	}
	return missing
}

func (c *Component) exportDetailCached(h Host, ref browse.Ref) bool {
	snap := h.Snapshot()
	ref = ref.WithScopeFallback(snap.Scope)
	sess := h.Session()
	if !snap.HasSession || sess.Fetch == nil {
		return false
	}
	_, ok := sess.Fetch.Cached(ref.Scope.CacheKey(), snap.TypeName, ref.Identifier)
	return ok
}

func (c *Component) StartAllPropertiesExportJob(h Host, path string) tea.Cmd {
	// Singularity guard (spec invariant ExportJobTargetIsSingular): a second
	// start while a job runs must not close the live job's file mid-stream or
	// abandon its partial output. The UI key routing already makes this
	// unreachable; the guard keeps the component seam safe on its own.
	if c.SaveExport.Job.Active {
		h.SetStatus("⚠ export already running")
		return nil
	}
	scope := h.Snapshot().Scope
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		h.ShowError("Export failed", "ExportResources", "", scope, err, ErrorField{Label: "path", Value: path})
		return nil
	}
	missing := c.exportAllPropertiesMissingRefs(h)
	if err := c.enqueueExportDetails(h, missing); err != nil {
		_ = f.Close()
		h.ShowError("Export failed", "ExportResources", "", scope, err, ErrorField{Label: "path", Value: path})
		return nil
	}
	c.SaveExport.startJob(path, f, len(h.Browse().List.IDs), missing)
	h.SetStatus("")
	busy := h.SetBusy(true)
	c.flushExportReadyRows(h)
	if !c.SaveExport.Job.Active {
		return nil
	}
	return tea.Batch(busy, browse.WaitForDetail(h.Session().Fetch.Results()))
}

func (c *Component) enqueueExportDetails(h Host, refs []browse.Ref) error {
	sess := h.Session()
	if sess.Fetch == nil || !h.Snapshot().HasSession {
		return fmt.Errorf("detail fetcher is not configured")
	}
	for _, ref := range refs {
		req, err := c.exportDetailRequest(h, ref)
		if err != nil {
			return err
		}
		sess.Fetch.EnqueueDetailRequestPriority(req)
	}
	return nil
}

func (c *Component) exportDetailRequest(h Host, ref browse.Ref) (fetch.DetailRequest, error) {
	ref = ref.WithScopeFallback(h.Snapshot().Scope)
	return h.DetailRequest(ref, true)
}

// HandleExportDetailReady feeds one streamed detail result into the export
// job (no-op when inactive). The app's detail-ready handler calls it in
// position — the mutate analogue of browse's PageFlow seam.
func (c *Component) HandleExportDetailReady(h Host, msg browse.DetailReadyMsg, ref browse.Ref) {
	job := &c.SaveExport.Job
	if !job.Active {
		return
	}
	if msg.Err != nil {
		if _, ok := job.Pending[ref]; ok {
			c.failExportJob(h, msg.Err)
		}
		return
	}
	if _, ok := job.Pending[ref]; ok {
		delete(job.Pending, ref)
		job.Fetched++
	}
	c.flushExportReadyRows(h)
}

// ExportJobActive reports whether the all-properties export job is running —
// the app's spinner arbiter and activity text read it.
func (c *Component) ExportJobActive() bool { return c.SaveExport.Job.Active }

func (c *Component) flushExportReadyRows(h Host) {
	job := &c.SaveExport.Job
	list := &h.Browse().List
	for job.Active && job.Written < job.Total {
		ref := browse.Ref{
			Scope:      list.ScopeAt(h, job.Written),
			Identifier: list.IDs[job.Written],
		}.WithScopeFallback(h.Snapshot().Scope)
		if !c.exportDetailCached(h, ref) {
			return
		}
		row, err := c.exportAllPropertiesRow(h, job.Written)
		if err != nil {
			c.failExportJob(h, err)
			return
		}
		if err := job.encoder.Encode(row); err != nil {
			c.failExportJob(h, err)
			return
		}
		list.PatchDetailRef(h, ref)
		job.Written++
	}
	if job.Active && job.Written >= job.Total {
		c.finishExportJob(h)
	}
}

func (c *Component) finishExportJob(h Host) {
	job := c.SaveExport.Job
	if err := c.SaveExport.closeJob(); err != nil {
		h.CloseOverlay()
		h.ShowError("Export failed", "ExportResources", "", h.Snapshot().Scope, err, ErrorField{Label: "path", Value: job.Path})
		return
	}
	h.CloseOverlay()
	h.SetStatus("exported " + Pluralize(job.Written, "row") + " to " + job.Path)
}

func (c *Component) failExportJob(h Host, err error) {
	path := c.SaveExport.Job.Path
	_ = c.SaveExport.closeJob()
	h.CloseOverlay()
	h.ShowError("Export failed", "ExportResources", "", h.Snapshot().Scope, err, ErrorField{Label: "path", Value: path})
}

// cancelExportJob stops the running all-properties export on the operator's
// esc: close the job's file, remove the partial output — only the exact
// Job.Path this job created via O_EXCL, the same ownership caution as
// RemoveIfTemp — then clear busy and tear the overlay down. Detail results
// still in flight for the old job land as no-ops (HandleExportDetailReady
// drops them once Job.Active is false).
func (c *Component) cancelExportJob(h Host) tea.Cmd {
	job := &c.SaveExport.Job
	if !job.Active {
		return nil
	}
	path := job.Path
	_ = c.SaveExport.closeJob()
	_ = os.Remove(path)
	busy := h.SetBusy(false)
	h.CloseOverlay()
	h.SetStatus("export cancelled; removed partial " + path)
	return busy
}

func (c *Component) exportAllPropertiesRow(h Host, idx int) (map[string]any, error) {
	list := &h.Browse().List
	if idx < 0 || idx >= len(list.IDs) {
		return nil, fmt.Errorf("row %d is out of range", idx)
	}
	ref := browse.Ref{
		Scope:      list.ScopeAt(h, idx),
		Identifier: list.IDs[idx],
	}
	raw, err := c.exportDetailJSON(h, ref)
	if err != nil {
		return nil, err
	}
	out, err := parseExportProperties(raw)
	if err != nil {
		return nil, fmt.Errorf("decode properties for %s: %w", ref.Identifier, err)
	}
	if list.ShowGroupOrigins {
		origin := h.GroupOrigin(ref.Scope)
		out["AccountID"] = origin.AccountID
		out["Region"] = origin.Region
	}
	out["Identifier"] = ref.Identifier
	return out, nil
}

// exportDetailJSON reads a row's detail from the fetch cache. It runs on the
// Update goroutine inside the export job's flush loop, which only calls it
// for rows exportDetailCached already confirmed — missing details are fetched
// through the priority lane (enqueueExportDetails), never synchronously here.
// A miss therefore means the entry was evicted between check and read; fail
// the row so the job surfaces it instead of blocking on a network call.
func (c *Component) exportDetailJSON(h Host, ref browse.Ref) (string, error) {
	snap := h.Snapshot()
	ref = ref.WithScopeFallback(snap.Scope)
	if !snap.HasSession {
		return "", fmt.Errorf("save/export applies to the resource list")
	}
	sess := h.Session()
	if sess.Fetch == nil {
		return "", fmt.Errorf("detail fetcher is not configured")
	}
	raw, ok := sess.Fetch.Cached(ref.Scope.CacheKey(), snap.TypeName, ref.Identifier)
	if !ok {
		return "", fmt.Errorf("detail for %s is no longer cached", ref.Identifier)
	}
	return raw, nil
}

func parseExportProperties(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}, nil
	}
	var out map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func exportRowObject(columns, values []string) map[string]string {
	out := make(map[string]string, len(columns))
	for i, column := range columns {
		value := ""
		if i < len(values) {
			value = values[i]
		}
		out[column] = value
	}
	return out
}

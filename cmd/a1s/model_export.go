package main

import (
	"encoding/json"
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

func (m *model) openSaveExport() tea.Cmd {
	if m.state != screenResourceList {
		m.status = "⚠ save/export applies to the resource list"
		return nil
	}
	if len(m.resourceList.ids) == 0 {
		m.status = "⚠ no loaded resources to export"
		return nil
	}
	m.overlay = overlaySaveExport
	m.status = ""
	m.propagateSize()
	typeName := ""
	if m.aws != nil {
		typeName = m.aws.typeName
	}
	return m.saveExport.open(defaultExportPath(typeName, time.Now()))
}

func (m *model) beginPrefetchAll() tea.Cmd {
	if m.state != screenResourceList {
		m.status = "⚠ prefetch-all applies to the resource list"
		return nil
	}
	if m.overlay != overlayNone {
		m.closeOverlay()
	}
	if m.shouldWarnPrefetchAll() {
		return m.prefetchWarn.open(m)
	}
	return m.startPrefetchAll()
}

func (m *model) shouldWarnPrefetchAll() bool {
	cfg := m.cfg.BulkWarningConfig()
	if cfg.DismissedDefault {
		return false
	}
	return len(m.resourceList.ids) >= cfg.InitialThreshold
}

func (m *model) startPrefetchAll() tea.Cmd {
	m.resourceList.fillAll = m.activeGroupScopeID == ""
	details := m.resourceList.ensureAllDetails(m)
	m.spinnerActive = m.spinnerActive || (m.fetch != nil && !m.fetch.Idle())
	var more tea.Cmd
	if m.activeGroupScopeID == "" {
		more = m.resourceList.maybeFillPages(m)
	}
	if more == nil {
		if m.activeGroupScopeID == "" && m.resourceList.nextToken != nil {
			m.status = "prefetch will continue after the current page load"
		} else if len(m.resourceList.ids) == 0 {
			m.resourceList.fillAll = false
			m.status = "no loaded resources to prefetch"
		} else {
			m.resourceList.fillAll = false
			m.status = "prefetch queued for " + pluralize(len(m.resourceList.ids), "loaded row")
		}
		return details
	}
	m.status = "prefetching all resource pages"
	return tea.Batch(details, more)
}

func defaultExportPath(typeName string, t time.Time) string {
	return "a1s-" + exportSlug(typeName) + "-" + t.Format("20060102-150405") + ".jsonl"
}

func exportSlug(typeName string) string {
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

func (m *model) exportShownColumnsJSONL(path string) (int, error) {
	if m.state != screenResourceList {
		return 0, fmt.Errorf("save/export applies to the resource list")
	}
	columns := m.resourceList.exportColumnNames()
	if len(columns) == 0 || len(m.resourceList.ids) == 0 {
		return 0, fmt.Errorf("no loaded resources to export")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for i := range m.resourceList.ids {
		if err := enc.Encode(exportRowObject(columns, m.resourceList.exportRowValues(m, i))); err != nil {
			return i, err
		}
	}
	return len(m.resourceList.ids), nil
}

func (m *model) exportAllPropertiesMissingRefs() []resourceRef {
	if m.state != screenResourceList || len(m.resourceList.ids) == 0 {
		return nil
	}
	missing := make([]resourceRef, 0, len(m.resourceList.ids))
	for i := range m.resourceList.ids {
		ref := resourceRef{
			Scope:      m.resourceList.scopeAt(m, i),
			Identifier: m.resourceList.ids[i],
		}
		if !m.exportDetailCached(ref) {
			missing = append(missing, ref.WithScopeFallback(m.browseScope()))
		}
	}
	return missing
}

func (m *model) exportDetailCached(ref resourceRef) bool {
	ref = ref.WithScopeFallback(m.browseScope())
	if m.aws == nil || m.fetch == nil {
		return false
	}
	_, ok := m.fetch.Cached(ref.Scope.CacheKey(), m.aws.typeName, ref.Identifier)
	return ok
}

func (m *model) startAllPropertiesExportJob(path string) tea.Cmd {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		m.showErrorModal("Export failed", err, m.resourceErrorFields("ExportResources", "", m.browseScope(), errorModalField{Label: "path", Value: path})...)
		return nil
	}
	missing := m.exportAllPropertiesMissingRefs()
	if err := m.enqueueExportDetails(missing); err != nil {
		_ = f.Close()
		m.showErrorModal("Export failed", err, m.resourceErrorFields("ExportResources", "", m.browseScope(), errorModalField{Label: "path", Value: path})...)
		return nil
	}
	m.saveExport.startJob(path, f, len(m.resourceList.ids), missing)
	m.status = ""
	m.spinnerActive = true
	m.flushExportReadyRows()
	if !m.saveExport.job.active {
		return nil
	}
	return tea.Batch(m.spinner.Tick, browse.WaitForDetail(m.fetch.Results()))
}

func (m *model) enqueueExportDetails(refs []resourceRef) error {
	if m.fetch == nil || m.aws == nil {
		return fmt.Errorf("detail fetcher is not configured")
	}
	for _, ref := range refs {
		req, err := m.exportDetailRequest(ref)
		if err != nil {
			return err
		}
		m.fetch.EnqueueDetailRequestPriority(req)
	}
	return nil
}

func (m *model) exportDetailRequest(ref resourceRef) (fetch.DetailRequest, error) {
	ref = ref.WithScopeFallback(m.browseScope())
	return m.detailRequestForRef(ref, true)
}

func (m *model) handleExportDetailReady(msg resourceDetailReadyMsg, ref resourceRef) {
	job := &m.saveExport.job
	if !job.active {
		return
	}
	if msg.Err != nil {
		if _, ok := job.pending[ref]; ok {
			m.failExportJob(msg.Err)
		}
		return
	}
	if _, ok := job.pending[ref]; ok {
		delete(job.pending, ref)
		job.fetched++
	}
	m.flushExportReadyRows()
}

func (m *model) flushExportReadyRows() {
	job := &m.saveExport.job
	for job.active && job.written < job.total {
		ref := resourceRef{
			Scope:      m.resourceList.scopeAt(m, job.written),
			Identifier: m.resourceList.ids[job.written],
		}.WithScopeFallback(m.browseScope())
		if !m.exportDetailCached(ref) {
			return
		}
		row, err := m.exportAllPropertiesRow(job.written)
		if err != nil {
			m.failExportJob(err)
			return
		}
		if err := job.encoder.Encode(row); err != nil {
			m.failExportJob(err)
			return
		}
		m.resourceList.patchDetailRef(m, ref)
		job.written++
	}
	if job.active && job.written >= job.total {
		m.finishExportJob()
	}
}

func (m *model) finishExportJob() {
	job := m.saveExport.job
	if err := m.saveExport.closeJob(); err != nil {
		m.closeOverlay()
		m.showErrorModal("Export failed", err, m.resourceErrorFields("ExportResources", "", m.browseScope(), errorModalField{Label: "path", Value: job.path})...)
		return
	}
	m.closeOverlay()
	m.status = "exported " + pluralize(job.written, "row") + " to " + job.path
}

func (m *model) failExportJob(err error) {
	path := m.saveExport.job.path
	_ = m.saveExport.closeJob()
	m.closeOverlay()
	m.showErrorModal("Export failed", err, m.resourceErrorFields("ExportResources", "", m.browseScope(), errorModalField{Label: "path", Value: path})...)
}

func (m *model) exportAllPropertiesRow(idx int) (map[string]any, error) {
	if idx < 0 || idx >= len(m.resourceList.ids) {
		return nil, fmt.Errorf("row %d is out of range", idx)
	}
	ref := resourceRef{
		Scope:      m.resourceList.scopeAt(m, idx),
		Identifier: m.resourceList.ids[idx],
	}
	raw, err := m.exportDetailJSON(ref)
	if err != nil {
		return nil, err
	}
	out, err := parseExportProperties(raw)
	if err != nil {
		return nil, fmt.Errorf("decode properties for %s: %w", ref.Identifier, err)
	}
	if m.resourceList.showGroupOrigins {
		origin := m.groupOriginForScope(ref.Scope)
		out["AccountID"] = origin.AccountID
		out["Region"] = origin.Region
	}
	out["Identifier"] = ref.Identifier
	return out, nil
}

// exportDetailJSON reads a row's detail from the fetch cache. It runs on the
// Update goroutine inside the export job's flush loop, which only calls it for
// rows exportDetailCached already confirmed — missing details are fetched
// through the priority lane (enqueueExportDetails), never synchronously here.
// A miss therefore means the entry was evicted between check and read; fail
// the row so the job surfaces it instead of blocking on a network call.
func (m *model) exportDetailJSON(ref resourceRef) (string, error) {
	ref = ref.WithScopeFallback(m.browseScope())
	if m.aws == nil {
		return "", fmt.Errorf("save/export applies to the resource list")
	}
	if m.fetch == nil {
		return "", fmt.Errorf("detail fetcher is not configured")
	}
	raw, ok := m.fetch.Cached(ref.Scope.CacheKey(), m.aws.typeName, ref.Identifier)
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

func (s *resourceListScreen) exportColumnNames() []string {
	columns := make([]string, 0, len(s.cols)+1)
	columns = append(columns, "Identifier")
	columns = append(columns, s.cols...)
	return columns
}

func (s *resourceListScreen) exportRowValues(m *model, idx int) []string {
	if idx < 0 || idx >= len(s.ids) {
		return nil
	}
	raw := ""
	if idx < len(s.listProps) {
		raw = s.listProps[idx]
	}
	row := s.buildRow(m, idx, s.ids[idx], raw)
	if s.showMarkColumn() && len(row) > 0 {
		row = row[1:]
	}
	return append([]string(nil), row...)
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

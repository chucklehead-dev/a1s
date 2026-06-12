package main

import (
	"context"
	"encoding/json"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/refs"
)

// List-scan resolution for true secondary keys.
//
// A related reference whose value is a TRUE secondary key — e.g. an
// AWS::EC2::SecurityGroup GroupId referenced where the target type's primary
// identifier is Id — cannot be fetched by primary identifier, and ARN
// derivation cannot recover it either. The designed fallback runs ONLY on
// explicit enter of such a row: list the target type in the source row's
// origin scope page by page, match the secondary value against each listed
// resource's Properties at the catalogued field, and on a hit peek the FOUND
// primary identifier. Until the operator enters one of these rows nothing
// changes — secondary-key rows stay rendered dimmed exactly as before.
//
// The scan is bounded (a hard page cap), cancellable (esc aborts; a newer
// scan or any newer related/peek action supersedes it via the generation
// token), and status-visible ("searching <type>… (page N)" in the status
// line while it runs).

// relatedScanMaxPages caps how many ListResources pages a single secondary-key
// scan walks before giving up with an honest status. CloudControl's default
// page size is small (the browse PageSize, typically a few dozen), so 20 pages
// scans a few hundred-to-thousand resources — enough to resolve a reference in
// a normally-sized account without turning an unresolved hint into an
// unbounded, rate-burning full-type sweep. Past the cap the scan stops and
// reports that the target was not found within the searched window.
const relatedScanMaxPages = 20

// relatedScan is the live state of one in-flight secondary-key list-scan. It
// lives on relatedScreen (not the model) so the related overlay owns its own
// fallback; gen is the stale-guard token (bumped on every scan start, on esc,
// and whenever a peek opens), so a result for a superseded scan is dropped.
type relatedScan struct {
	gen      int    // stale-guard token; a page result whose gen != this is dropped
	active   bool   // a scan is currently running (drives the status line)
	target   string // the target resource type being listed
	value    string // the secondary-key value being matched
	field    string // the Properties field the value is matched against
	page     int    // 1-based number of the page currently in flight
	scope    browseScope
	srcField string // the related row's display field (for the give-up status)
}

// relatedScanPageMsg delivers one listed page of a secondary-key scan back to
// the UI. Gen is the stale discriminator (see relatedScan.gen): a page for a
// superseded or cancelled scan is dropped. Err carries a list failure.
type relatedScanPageMsg struct {
	Gen       int
	Target    string
	Value     string
	Field     string
	Page      int
	Scope     browseScope
	SrcField  string
	IDs       []string
	Props     []string
	NextToken *string
	Err       error
}

// beginSecondaryKeyScan starts (or restarts) a list-scan for the selected
// secondary-key related row. It is the enter handler for non-jumpable rows
// that carry a scannable field; rows without a pinned field fall back to the
// plain "secondary key — not jumpable" notice (handled by the caller).
// Returns ok=false when no scan is possible for the row.
func (m *model) beginSecondaryKeyScan(row refs.Populated) (tea.Cmd, bool) {
	field, ok := row.SecondaryKeyField()
	if !ok {
		return nil, false
	}
	lister, err := m.resourceListerForScope(m.related.src.ref.Scope)
	if err != nil {
		m.status = "could not search " + row.Target + ": " + err.Error()
		return nil, true
	}
	scope := m.related.src.ref.Scope.WithFallback(m.browseScope())
	s := &m.related.scan
	s.gen++
	s.active = true
	s.target = row.Target
	s.value = row.Value
	s.field = field
	s.page = 1
	s.scope = scope
	s.srcField = row.Field
	m.status = scanStatus(row.Target, 1)
	m.spinnerActive = true
	return tea.Batch(
		m.spinner.Tick,
		relatedScanPageCmd(lister, *s, nil, m.browse.Session.FetchCfg.PageSize),
	), true
}

// scanStatus is the progress text shown while a scan walks pages.
func scanStatus(target string, page int) string {
	return fmt.Sprintf("searching %s… (page %d)", target, page)
}

// relatedScanPageCmd lists one page of the scan target in the scan's scope and
// returns it as a relatedScanPageMsg stamped with the scan generation. It
// mirrors browse.LoadPage but reports back through the scan message rather than
// the browse page pipeline (the scan is deliberately outside the browse
// target).
func relatedScanPageCmd(lister resourceLister, s relatedScan, nextToken *string, pageSize int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		page, err := lister.ListResources(ctx, s.target, nextToken, pageSize)
		return relatedScanPageMsg{
			Gen:       s.gen,
			Target:    s.target,
			Value:     s.value,
			Field:     s.field,
			Page:      s.page,
			Scope:     s.scope,
			SrcField:  s.srcField,
			IDs:       page.IDs,
			Props:     page.Props,
			NextToken: page.NextToken,
			Err:       err,
		}
	}
}

// handleRelatedScanPage processes one landed scan page: drop it if stale,
// surface a list error, peek the found primary identifier on a match, request
// the next page while under the cap, or give up honestly. It is wired into the
// root Update dispatch (model_update.go).
func (m *model) handleRelatedScanPage(msg relatedScanPageMsg) tea.Cmd {
	s := &m.related.scan
	// Stale guard: a result whose generation no longer matches (esc cancelled
	// the scan, a newer scan started, or a peek/related action superseded it)
	// is dropped without effect.
	if !s.active || msg.Gen != s.gen {
		return nil
	}
	if msg.Err != nil {
		s.active = false
		m.spinnerActive = m.fetch != nil && !m.fetch.Idle()
		m.status = "could not search " + msg.Target + ": " + msg.Err.Error()
		return nil
	}
	if id, found := matchScanPage(msg.Field, msg.Value, msg.IDs, msg.Props); found {
		s.active = false
		// Peek the FOUND primary identifier in the source row's origin scope.
		// openPeek bumps the related scan generation implicitly via the next
		// scan, but a peek that opens here is the resolution itself.
		return m.openPeek(msg.Target, id, msg.Scope)
	}
	// No match on this page: continue while under the cap and more pages exist.
	if msg.NextToken != nil && msg.Page < relatedScanMaxPages {
		s.page = msg.Page + 1
		m.status = scanStatus(msg.Target, s.page)
		lister, err := m.resourceListerForScope(s.scope)
		if err != nil {
			s.active = false
			m.spinnerActive = m.fetch != nil && !m.fetch.Idle()
			m.status = "could not search " + msg.Target + ": " + err.Error()
			return nil
		}
		return tea.Batch(m.spinner.Tick, relatedScanPageCmd(lister, *s, msg.NextToken, m.browse.Session.FetchCfg.PageSize))
	}
	// Exhausted (no more pages) or hit the page cap: give up honestly.
	s.active = false
	m.spinnerActive = m.fetch != nil && !m.fetch.Idle()
	if msg.NextToken != nil {
		m.status = fmt.Sprintf("%s not found in first %d pages of %s", msg.SrcField, relatedScanMaxPages, msg.Target)
	} else {
		m.status = fmt.Sprintf("%s not found in %s", msg.SrcField, msg.Target)
	}
	return nil
}

// matchScanPage scans one page's parallel (IDs, Props) slices for a resource
// whose Properties carry field == value, returning that resource's primary
// identifier. Properties documents that do not parse, or lack the field, are
// skipped. The match is on the catalogued secondary-key field at the document
// root (the field the targetPath leaf names).
func matchScanPage(field, value string, ids, props []string) (string, bool) {
	for i, raw := range props {
		if i >= len(ids) {
			break
		}
		var doc map[string]any
		if json.Unmarshal([]byte(raw), &doc) != nil {
			continue
		}
		if v, ok := doc[field].(string); ok && v == value {
			return ids[i], true
		}
	}
	return "", false
}

// cancelRelatedScan aborts an in-flight scan (esc): it marks the scan inactive
// and bumps the generation so any in-flight page result is dropped. The status
// line is cleared by the caller's normal esc handling.
func (s *relatedScan) cancel() {
	if s.active {
		s.active = false
		s.gen++
	}
}

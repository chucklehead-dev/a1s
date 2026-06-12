package main

import (
	"context"
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// A peek is a read-only YAML view of a RELATED resource (a jumpable row from
// the related-references overlay), fetched in the source row's origin scope.
// Peeks stack: enter on a related row pushes one level, esc pops one level,
// and 'o' on a peek chains into the peeked resource's own references. The
// active browse target (scope, type, list, generation) never changes.

// peekEntry is one level of the peek stack. The embedded browse.DetailScreen
// supplies the loading/show/error rendering and viewport scrolling the main
// detail view uses; json keeps the raw Properties for chaining 'o'.
type peekEntry struct {
	token    int // stale-guard discriminator for the fetch (see peekDetailReadyMsg)
	typeName string
	ref      browse.Ref
	detail   browse.DetailScreen
	json     string
}

// peekDetailReadyMsg delivers a peeked resource's GetResource result. The
// stale guard discriminates by peek token (docs/ARCHITECTURE.md "Stale-Result
// Guards", known exceptions): the browse stamp does not apply because a peek
// is deliberately outside the browse target — its result stays valid across
// list refreshes, and a popped peek must drop its late result even though the
// browse generation never moved.
type peekDetailReadyMsg struct {
	Token    int
	TypeName string
	Ref      browse.Ref
	JSON     string
	Err      error
}

// openPeekFromRelated is the related-overlay enter handler: peek the selected
// reference's target resource. Secondary-key rows are not jumpable in v1
// (CloudControl fetches by primary identifier only).
func (m *model) openPeekFromRelated() tea.Cmd {
	row, ok := m.related.selected()
	if !ok {
		return nil
	}
	if !row.Jumpable {
		// A true secondary key cannot be fetched by primary identifier. If the
		// catalog pinned the target field, fall back to a bounded, cancellable
		// list-scan that resolves the value to a primary identifier and peeks
		// it; otherwise it stays a dead-end notice.
		if cmd, ok := m.beginSecondaryKeyScan(row); ok {
			return cmd
		}
		m.status = "secondary key — not jumpable"
		return nil
	}
	return m.openPeek(row.Target, row.Value, m.related.src.ref.Scope)
}

// openPeek pushes one peek level for (typeName, identifier) fetched in the
// origin scope (same credential/region as the source row). A cached detail
// renders immediately; otherwise the resolved priority getter for that scope
// fetches it outside the browse fetch pipeline.
func (m *model) openPeek(typeName, identifier string, scope browseScope) tea.Cmd {
	ref := browse.Ref{Scope: scope.WithFallback(m.browseScope()), Identifier: identifier}
	m.peekSeq++
	entry := peekEntry{token: m.peekSeq, typeName: typeName, ref: ref, detail: browse.NewDetailScreen()}
	entry.detail.ResetRef(ref)
	m.peeks = append(m.peeks, entry)
	m.status = ""
	m.setOverlay(overlayPeek) // propagateSize sizes the new entry
	top := m.peekTop()
	if raw, ok := m.fetch.Cached(ref.Scope.CacheKey(), typeName, ref.Identifier); ok {
		top.json = raw
		top.detail.ShowJSONRef(ref, raw)
		return nil
	}
	getter, err := m.priorityDetailGetterForScope(ref.Scope)
	if err != nil {
		top.detail.ShowErrorRef(ref, err)
		return nil
	}
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, peekDetailCmd(getter, entry.token, typeName, ref))
}

// peekDetailCmd fetches one resource of an arbitrary type directly through
// the given scope-resolved getter (mirrors browse.LoadDetail; the streamed
// fetch pipeline is type-bound to the active browse session).
func peekDetailCmd(getter fetch.DetailGetter, token int, typeName string, ref browse.Ref) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		raw, err := getter.GetDetail(ctx, typeName, ref.Identifier)
		return peekDetailReadyMsg{Token: token, TypeName: typeName, Ref: ref, JSON: raw, Err: err}
	}
}

// handlePeekDetailReady renders a landed peek fetch into its stack entry. The
// token is the stale discriminator: a result whose token is no longer on the
// stack (popped, or the chain was abandoned) is dropped.
func (m *model) handlePeekDetailReady(msg peekDetailReadyMsg) {
	entry := m.peekByToken(msg.Token)
	if entry == nil {
		return
	}
	if msg.Err != nil {
		entry.detail.ShowErrorRef(msg.Ref, msg.Err)
	} else {
		entry.json = msg.JSON
		entry.detail.ShowJSONRef(msg.Ref, msg.JSON)
		// Cache under the peeked type/scope so re-peeking (and the chained
		// related overlay's cache probe) is instant.
		m.fetch.Store(msg.Ref.Scope.CacheKey(), msg.TypeName, msg.Ref.Identifier, msg.JSON)
	}
	m.spinnerActive = m.mutate.ExportJobActive() || !m.fetch.Idle()
}

func (m *model) peekTop() *peekEntry {
	if len(m.peeks) == 0 {
		return nil
	}
	return &m.peeks[len(m.peeks)-1]
}

func (m *model) peekByToken(token int) *peekEntry {
	for i := range m.peeks {
		if m.peeks[i].token == token {
			return &m.peeks[i]
		}
	}
	return nil
}

// popPeek unwinds one peek level; the last pop closes the overlay back to
// the unchanged browse surface underneath.
func (m *model) popPeek() {
	if n := len(m.peeks); n > 0 {
		m.peeks = m.peeks[:n-1]
	}
	if len(m.peeks) == 0 {
		m.closeOverlay()
	}
}

// peekAdapter binds the peek stack onto the registry's screenController
// contract; it always routes to the TOP stack entry.
type peekAdapter struct{ m *model }

var _ screenController = peekAdapter{}

func (a peekAdapter) update(m *model, msg tea.Msg) tea.Cmd { return m.updatePeek(msg) }
func (a peekAdapter) view(m *model) string                 { return m.peekView() }

// setSize sizes every stack entry (each reserves one line for the peek
// breadcrumb rendered in peekView, atop the detail screen's own header line).
func (a peekAdapter) setSize(w, h int) {
	for i := range a.m.peeks {
		a.m.peeks[i].detail.SetSize(w, h-1)
	}
}

func (a peekAdapter) helpBindings(m *model) []key.Binding {
	km := m.browse.Session.Keys
	return []key.Binding{km.Up, km.Down, keys.RelatedRefs, km.Back}
}

func (m *model) updatePeek(msg tea.Msg) tea.Cmd {
	top := m.peekTop()
	if top == nil {
		// Defensive: an empty stack under overlayPeek is a routing bug; fail
		// closed to the underlying screen.
		m.closeOverlay()
		return nil
	}
	if km, ok := msg.(tea.KeyPressMsg); ok {
		// The peeked detail's inline `/` search input owns every key while
		// focused (the overlayPeek filterActive entry gates global hotkeys
		// the same way the main detail view's textEntryFocused arm does).
		if top.detail.SearchFocused() {
			return top.detail.Update(m, msg)
		}
		// Refresh is swallowed: DetailScreen.Refresh would re-fetch through
		// the ACTIVE browse type, which a peeked resource is not (v1).
		if key.Matches(km, m.browse.Session.Keys.Refresh) {
			return nil
		}
		switch {
		case km.String() == "esc":
			// Mirror the main detail view: esc clears a committed search
			// first; the next esc pops the peek level.
			if top.detail.SearchActive() {
				return top.detail.Update(m, msg)
			}
			m.popPeek()
			return nil
		case relatedKey(km):
			// Chain: open the peeked resource's own references. Its raw
			// Properties are already in hand, so the overlay opens loaded.
			if !top.detail.Loaded() {
				return nil
			}
			m.related.open(m, top.typeName, top.ref, top.json, true)
			m.setOverlay(overlayRelated)
			return nil
		}
	}
	// Everything else (scroll keys) drives the top entry's viewport; its own
	// esc/refresh arms are unreachable past the interceptions above.
	return top.detail.Update(m, msg)
}

func (m *model) peekView() string {
	top := m.peekTop()
	if top == nil {
		return ""
	}
	crumb := m.styles.Dim.Render(fmt.Sprintf("peek %d · %s", len(m.peeks), top.typeName))
	return lipgloss.JoinVertical(lipgloss.Left, crumb, top.detail.View(m))
}

package main

// Browser-screen hotkey dispatch helpers, split out of model_update.go so the
// root dispatch file stays within its length budget. handleBrowserKeys (in
// model_update.go) routes the columns/errors/prefetch/mutation/related cases
// and delegates the row-action keys here; the read-only gate that the
// AWS-mutating entry points share lives here too.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// handleRowActionKeys dispatches the resource-row action hotkeys that open a
// pane or modal over the browser: the read-only logs/history/metrics panes,
// the SSM session modal and Lambda invoke modal (both AWS-mutating, so
// gated), and copy-identifier. Each is type-gated and falls through (handled
// false) when its gate is closed, so overloaded keys keep their list
// behaviour.
func (m *model) handleRowActionKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.browse.Session.Keys.Logs):
		// Logs are gated to log-capable types; everywhere else the key falls
		// through so the list's h/l column panning keeps working.
		if m.logStreamAvailable() {
			return m.openLogStream(), true
		}
	case key.Matches(msg, m.browse.Session.Keys.History):
		// CloudTrail history is available on any selected list row.
		if m.state == screenResourceList && m.browse.List.SelectedID() != "" {
			return m.openTrailStream(), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Metrics):
		// The metrics pane is gated to catalogued types; on an uncatalogued
		// type openMetrics is a no-op with a status note, so `M` is handled
		// either way (no fall-through to a list binding — `M` is unbound on
		// the table).
		if m.state == screenResourceList && m.browse.List.SelectedID() != "" {
			return m.openMetrics(), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Session):
		// SSM sessions are gated to AWS::EC2::Instance rows; elsewhere the key
		// falls through. Both session kinds (shell AND port forward) sit
		// behind the read-only gate: each hands the operator a live channel
		// into the instance.
		if m.sessionAvailable() {
			if m.readOnlyGate() {
				return nil, true
			}
			return m.openSessionModal(), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Copy):
		// Copy the selected row's identifier to the system clipboard via
		// OSC 52. Works from the list (selected row) and the detail view
		// (open resource). A no-op when there is no identifier.
		return m.copyActiveIdentifier(), true
	case key.Matches(msg, m.browse.Session.Keys.Invoke):
		// Lambda invoke is gated to AWS::Lambda::Function rows; elsewhere the
		// key falls through. Invoke is behind the read-only gate: it calls
		// lambda:Invoke which runs the function (side effects).
		if m.invokeAvailable() {
			if m.readOnlyGate() {
				return nil, true
			}
			return m.openInvokeModal(), true
		}
	}
	return nil, false
}

// handleMutationEntryKeys dispatches the write-surface entry hotkeys
// (create/edit/delete/save-export), each behind the read-only gate where it
// mutates AWS.
func (m *model) handleMutationEntryKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.browse.Session.Keys.Create):
		// Create is list-only: it seeds a new resource of the current type.
		if m.state == screenResourceList {
			if m.readOnlyGate() {
				return nil, true
			}
			return m.mutate.OpenCreate(m), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Edit):
		// Edit works from the list (selected row) AND the detail view (the open
		// resource), like Delete. A no-op with no target (openEdit returns nil).
		if m.readOnlyGate() {
			return nil, true
		}
		return m.mutate.OpenEdit(m), true
	case key.Matches(msg, m.browse.Session.Keys.Delete):
		// Delete works from the list (selected row) AND the detail view (the open
		// resource). A no-op with no target (openDeleteOverlay returns nil).
		if m.readOnlyGate() {
			return nil, true
		}
		return m.openDeleteOverlay(), true
	case key.Matches(msg, m.browse.Session.Keys.Tag):
		// The bulk tag editor is list-only: it applies to marked rows (else
		// the selected row). A no-op with no target (OpenTagEditor returns nil).
		if m.state == screenResourceList {
			if m.readOnlyGate() {
				return nil, true
			}
			return m.mutate.OpenTagEditor(m), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Save):
		if m.state == screenResourceList {
			return m.mutate.OpenSaveExport(m), true
		}
	}
	return nil, false
}

// readOnlyGate blocks an AWS-mutating entry point in read-only mode. The
// gate lives here at the entry-point dispatch level — never deeper in the
// mutate flows — so cancel paths, browsing, export, and prefetch (which
// don't mutate AWS) stay untouched.
func (m *model) readOnlyGate() bool {
	if !m.readOnly {
		return false
	}
	m.status = "⚠ read-only mode"
	return true
}

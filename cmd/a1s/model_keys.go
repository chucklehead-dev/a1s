package main

// Browser-only key dispatch, split from model_update.go along its guard seam
// to honor the file-length ratchet. Order within handleBrowserKeys mirrors the
// header help; unhandled keys fall through to the screens.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// handleBrowserKeys dispatches the browser-only navigation hotkeys (list and
// detail screens, no overlay open). Unhandled keys fall through to the
// screens so overloads like l (logs on log-capable types, column panning
// otherwise) keep working.
func (m *model) handleBrowserKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.overlay == overlayNone && (m.state == screenResourceList || m.state == screenResourceDetail) {
		// Type-scoped row actions (the service-action registry) are consulted
		// FIRST, so a type-specific action wins over a generic key with the same
		// binding — notably '+' = produce/publish on a streamable row (e.g. an
		// SNS topic) vs '+' = create elsewhere. The registry's Applies type-gates
		// keep overloads like l = logs / column-pan working; unmatched keys fall
		// through to the generic browser keys below. (dispatchServiceAction
		// checks the keypress before Applies, so this stays a cheap walk.)
		if cmd, handled := m.dispatchServiceAction(msg); handled {
			return cmd, true
		}
		switch {
		case key.Matches(msg, m.browse.Session.Keys.Columns):
			// Columns apply to the list; only open the picker from the list screen.
			if m.state == screenResourceList {
				return m.openColumnPicker(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Errors):
			if m.state == screenResourceList {
				return m.openGroupedErrors(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Prefetch):
			if m.state == screenResourceList {
				return m.beginPrefetchAll(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Create),
			key.Matches(msg, m.browse.Session.Keys.Edit),
			key.Matches(msg, m.browse.Session.Keys.Delete),
			key.Matches(msg, m.browse.Session.Keys.Tag),
			key.Matches(msg, m.browse.Session.Keys.Save):
			return m.handleMutationEntryKeys(msg)
		case relatedKey(msg):
			// Related references work from the list (selected row) AND the
			// detail view (the open resource). A no-op with no target. The
			// contexts table's 'o' (sso-role/new) is a different screen and
			// unreachable from this browser-only block.
			return m.openRelated(), true
		}
		// Resource-row action hotkeys (logs/history/metrics/session/invoke/
		// copy/drills/produce) were already handled above by the registry; an
		// unmatched key here falls through to the screens.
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

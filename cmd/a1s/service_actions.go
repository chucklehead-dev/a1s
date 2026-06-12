package main

// The service-action registry: the single table that wires type-scoped row
// actions into the browser key dispatch AND the data-driven help screen. It is
// the row-action sibling of screenRegistry/overlayRegistry — adding a service
// hotkey is appending one ServiceAction entry, never a new case in
// handleRowActionKeys plus a new branch in helpServiceSections.
//
// This is service-wave SLICE 0, the keystone seam. It lands no new surface: the
// first entries (slice 1, model_service_actions.go) port the already-shipped
// SSM-session, Lambda-invoke, and copy-identifier actions onto the table to
// prove the seam preserves behaviour. Future service features (S3, Kinesis,
// SQS, DynamoDB, …) append entries and a cluster package; dispatch and help are
// closed for modification.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// ServiceAction is one registered, type-scoped row action. The registry it
// belongs to is the single source consumed by dispatch (Factory) and the
// fullscreen help section table (Section). It lives in cmd/a1s — never an
// internal package — because Factory references app concepts (*model, tea.Cmd),
// exactly as command/resource matching stays app-side.
type ServiceAction struct {
	// Key is the binding this action fires on. It reuses the rebindable keyMap
	// vocabulary (m.browse.Session.Keys.*) where the action is one of the common
	// verbs, captured per-build through KeyFor so config rebinds flow through.
	Key key.Binding

	// KeyFor resolves the live binding from the current key map. The map is a
	// per-session value (config rebinds applied at construction), so the binding
	// cannot be a package-level constant for rebindable actions — KeyFor reads it
	// from the passed map at dispatch and help time. For literal char bindings
	// owned by the service itself, KeyFor returns a fixed binding.
	KeyFor func(km keyMap) key.Binding

	// Applies is the TYPE-level gate, matching the pre-port *HelpBindings
	// helpers: it reports whether the action is meaningful for the current
	// resource type, ignoring the finer "is a row selected / am I on the list
	// screen" gating. It drives both the header-help bindings and which
	// keystrokes dispatch even considers. Capability-detected gates (log-capable
	// types, SSM-managed types, catalogued metric types) are expressible because
	// it is a predicate. The finer selection/state gate lives in the Factory,
	// which falls through (handled=false) when it is not satisfied — exactly as
	// the pre-port switch did.
	Applies func(m *model, typeName string) bool

	// Factory builds the tea.Cmd that opens the service surface and reports
	// whether the action handled the key. It is the ONLY place the surface is
	// opened, and the ONLY place an AWS-mutating action's readOnlyGate fires —
	// at the faithful pre-port point (after the selection gate, before opening),
	// never in dispatch, so a gated-but-unavailable key still falls through
	// silently (no spurious read-only status). A false handled lets the key fall
	// through to a non-service meaning (e.g. l = logs off log-capable types so
	// column panning keeps working).
	Factory func(m *model) (tea.Cmd, bool)

	// Section is the fullscreen-help section this row belongs to (e.g. "EC2",
	// "Lambda", "CloudWatch & CloudTrail"). HelpNote is the dimmed constraint note
	// rendered after the description (e.g. "SSM-managed instances only"). An entry
	// whose help row lives in a non-service section (copy-identifier, in Resource
	// Table) leaves Section empty and is skipped by serviceHelpSections.
	Section  string
	HelpNote string

	// ReadOnly marks an action that hands the operator a live channel into AWS or
	// mutates it (SSM session, Lambda invoke). It documents the gate the Factory
	// applies and lets help/header rendering dim the binding in read-only mode;
	// read actions (copy-identifier, props, logs, history, metrics) leave it false.
	ReadOnly bool
}

// binding resolves the action's live key.Binding from the current key map.
func (a ServiceAction) binding(km keyMap) key.Binding {
	if a.KeyFor != nil {
		return a.KeyFor(km)
	}
	return a.Key
}

// dispatchServiceAction is the single clause the browser key dispatch gains for
// the whole registry. It walks serviceActions in order and, for the first entry
// whose Applies(typeName) is true AND whose live binding matches the keypress,
// runs Factory and returns its (cmd, handled). Factory owns the finer
// selection/state gate and — for ReadOnly actions — the readOnlyGate, applied at
// the faithful pre-port point. An unmatched key returns handled=false so the
// dispatch falls through to the screens (preserving overloads like l = logs on
// log-capable types, column-pan elsewhere).
func (m *model) dispatchServiceAction(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	typeName := m.activeTypeName()
	km := m.browse.Session.Keys
	for _, action := range serviceActions {
		// Cheap keypress check before Applies: the gate may inspect (and JSON-
		// parse) the selected row's cached detail (e.g. logsReachableForSelected),
		// and dispatchServiceAction now runs on every browser keypress, so only
		// evaluate Applies for actions whose binding actually matched.
		if !key.Matches(msg, action.binding(km)) {
			continue
		}
		if !action.Applies(m, typeName) {
			continue
		}
		return action.Factory(m)
	}
	return nil, false
}

// activeTypeName is the resource type the current browser row belongs to, the
// single value every Applies predicate keys on. Empty when no AWS session is
// loaded (the predicates then report unavailable).
func (m *model) activeTypeName() string {
	if m.aws == nil {
		return ""
	}
	return m.aws.typeName
}

// serviceHelpSections groups the registry into the data-driven help screen's
// sections: one helpSection per Section value (first-appearance order), one
// helpRow per entry within it (registry order). This is the []helpSection
// provider the root model owns (C-1 resolved: registry exposes the provider,
// help screen consumes it). It is NOT filtered by the current row's type — the
// help screen documents every service hotkey so the operator can discover what
// each type offers, matching the pre-port helpServiceSections behaviour.
func serviceHelpSections(km keyMap) []helpSection {
	var sections []helpSection
	index := map[string]int{} // Section title -> position in sections
	for _, action := range serviceActions {
		if action.Section == "" {
			continue // help row lives in a non-service section (e.g. copy-id)
		}
		row := bindingRow(action.binding(km))
		if action.HelpNote != "" {
			row.note = action.HelpNote
		}
		if i, ok := index[action.Section]; ok {
			sections[i].rows = append(sections[i].rows, row)
			continue
		}
		index[action.Section] = len(sections)
		sections = append(sections, helpSection{title: action.Section, rows: []helpRow{row}})
	}
	return sections
}

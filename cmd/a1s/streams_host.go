package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// *model implements streams.Host: the streams cluster's facade onto the root
// model. Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ streams.Host = (*model)(nil)

// SetStatus and SetBusy are shared with browse.Host (same signatures, same
// model methods).

func (m *model) CloseStreamOverlay() { m.closeOverlay() }

// streamsPaneAdapter binds the carved pane screen (which takes streams.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type streamsPaneAdapter struct{ m *model }

var (
	_ screenController     = streamsPaneAdapter{}
	_ helpLayoutController = streamsPaneAdapter{}
)

func (a streamsPaneAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	pane := &m.streams.Pane
	// Kinesis-specific key interception: `d` (decode/peek) and '+' (produce).
	// These are checked before UpdatePane so they can short-circuit or delegate.
	if pane.Kind == streams.KindKinesis {
		if km, ok := msg.(tea.KeyPressMsg); ok && !pane.FilterFocused() && !pane.SaveFocused() {
			// Route partition-key prompt keystrokes when the produce prompt is open.
			if m.kinesisProduce.promptFocused {
				return m.handleKinesisProducePromptKey(km)
			}
			// '+' = produce: open $EDITOR to compose a new record body, then
			// prompt for a PartitionKey and call PutRecord. Gated by readOnly.
			// Sourced from the rebindable Produce binding (default '+').
			if key.Matches(km, m.browse.Session.Keys.Produce) {
				return m.openKinesisProduce()
			}
			// U = produce a record from a picked local file (cross-mode upload
			// key), then the same partition-key prompt. A MUTATION, read-only-
			// gated app-side before the shared filepicker opens.
			if km.String() == "U" {
				if m.readOnlyGate() {
					return nil
				}
				return m.openFilePicker(filePickerKinesis)
			}
			if km.String() == "d" {
				// `d` = decode: opens the peek viewport (same as enter) which
				// renders the record body through props.PropertiesToYAML when valid
				// JSON. peekContent already handles the JSON/plaintext decode path.
				// This is a read-only alias; no separate action needed.
				if !pane.Peeking() {
					return m.streams.UpdatePane(m, tea.KeyPressMsg{Code: tea.KeyEnter})
				}
			}
		}
	}
	// SFN-specific key interception: '+' = start-execution (produce binding):
	// starting an execution produces into the executions stream.
	if pane.Kind == streams.KindSFN {
		if km, ok := msg.(tea.KeyPressMsg); ok && !pane.FilterFocused() {
			if key.Matches(km, m.browse.Session.Keys.Produce) {
				// '+' = start-execution: open $EDITOR for the input JSON, then
				// call StartExecution. Gated by readOnly.
				return m.openSFNStart()
			}
		}
	}
	return m.streams.UpdatePane(m, msg)
}
func (a streamsPaneAdapter) view(m *model) string { return m.streams.PaneView() }
func (a streamsPaneAdapter) setSize(w, h int)     { a.m.streams.Pane.SetSize(w, h) }
func (a streamsPaneAdapter) helpBindings(m *model) []key.Binding {
	return m.streams.PaneHelpBindings()
}
func (a streamsPaneAdapter) helpLayout(m *model) helpLayout { return m.streams.PaneHelpLayout() }

package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// Adapters binding the carved browse screens (which take browse.Host, not
// *model) back onto the registry's screenController contract. Each is
// constructed per-lookup from the passed model, preserving the registry's
// pointer-into-the-passed-model rule.
type detailScreenAdapter struct{ m *model }

var _ screenController = detailScreenAdapter{}
var _ helpLayoutController = detailScreenAdapter{}

func (a detailScreenAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.browse.Detail.Update(m, msg)
}
func (a detailScreenAdapter) view(m *model) string { return m.browse.Detail.View(m) }
func (a detailScreenAdapter) setSize(w, h int)     { a.m.browse.Detail.SetSize(w, h) }
func (a detailScreenAdapter) helpBindings(m *model) []key.Binding {
	return m.browse.Detail.HelpBindings(m)
}
func (a detailScreenAdapter) helpLayout(m *model) helpLayout { return m.browse.Detail.HelpLayout(m) }

type listScreenAdapter struct{ m *model }

var _ screenController = listScreenAdapter{}
var _ helpLayoutController = listScreenAdapter{}

func (a listScreenAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.browse.UpdateList(m, msg)
}
func (a listScreenAdapter) view(m *model) string { return m.browse.List.View(m) }
func (a listScreenAdapter) setSize(w, h int)     { a.m.browse.List.SetSize(w, h) }
func (a listScreenAdapter) helpBindings(m *model) []key.Binding {
	bindings := append(m.browse.List.HelpBindings(m), m.streamHelpBindings()...)
	bindings = append(bindings, m.metricsHelpBindings()...)
	return append(bindings, m.sessionHelpBindings()...)
}

// helpLayout appends the event-stream, metrics, and SSM-session hotkeys
// app-side: the streams/metrics/sessions clusters own the type gates, so the
// browse package stays unaware of them.
func (a listScreenAdapter) helpLayout(m *model) helpLayout {
	layout := m.browse.List.HelpLayout(m)
	layout.Header = append(layout.Header, m.streamHelpBindings()...)
	layout.Header = append(layout.Header, m.metricsHelpBindings()...)
	layout.Header = append(layout.Header, m.sessionHelpBindings()...)
	return layout
}

type columnPickerAdapter struct{ m *model }

var _ screenController = columnPickerAdapter{}
var _ helpLayoutController = columnPickerAdapter{}

func (a columnPickerAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.browse.Columns.Update(m, msg)
}
func (a columnPickerAdapter) view(m *model) string { return m.browse.Columns.View(m) }
func (a columnPickerAdapter) setSize(w, h int)     { a.m.browse.Columns.SetSize(w, h) }
func (a columnPickerAdapter) helpBindings(m *model) []key.Binding {
	return m.browse.Columns.HelpBindings(m)
}
func (a columnPickerAdapter) helpLayout(m *model) helpLayout { return m.browse.Columns.HelpLayout(m) }

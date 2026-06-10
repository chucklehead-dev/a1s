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

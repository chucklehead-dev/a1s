package main

import (
	"strings"

	"charm.land/bubbles/v2/key"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

func (m *model) openResourceFilter() tea.Cmd {
	if m.overlay != overlayNone || m.state != screenResourceList {
		return nil
	}
	cmd := m.browse.Filter.Open(m.browse.List.FilterQuery)
	m.overlay = overlayResourceFilter
	m.propagateSize()
	return cmd
}

func (m *model) handleResourceFilterDebounced(msg browse.FilterDebouncedMsg) tea.Cmd {
	if msg.Seq != m.browse.Filter.Seq() || m.state != screenResourceList {
		return nil
	}
	return m.applyResourceFilter(msg.Query)
}

const filterStatusPrefix = "⚠ filter: "

func (m *model) applyResourceFilter(query string) tea.Cmd {
	if m.state != screenResourceList {
		return nil
	}
	m.browse.List.ApplyFilter(m, strings.TrimSpace(query))
	// Surface a regex compile error in the global status (the filter itself is
	// inert — all rows shown — until the pattern compiles). Only clear a
	// status THIS path wrote, so unrelated notices survive live filtering.
	if errText := m.browse.List.FilterError(); errText != "" {
		m.status = filterStatusPrefix + errText
	} else if strings.HasPrefix(m.status, filterStatusPrefix) {
		m.status = ""
	}
	return m.browse.List.EnsureDetails(m)
}

func (m *model) closeResourceFilter() tea.Cmd {
	if m.overlay == overlayResourceFilter {
		m.overlay = overlayNone
		m.propagateSize()
	}
	return nil
}

// filterScreenAdapter binds browse.FilterScreen onto screenController,
// interpreting its submit/cancel events into the app-level filter apply and
// overlay close.
type filterScreenAdapter struct{ m *model }

var _ screenController = filterScreenAdapter{}

func (a filterScreenAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	event, cmd := m.browse.Filter.Update(msg)
	switch event.Kind {
	case browse.FilterEventSubmit:
		return tea.Batch(cmd, m.applyResourceFilter(event.Query), m.closeResourceFilter())
	case browse.FilterEventCancel:
		return tea.Batch(cmd, m.closeResourceFilter())
	}
	return cmd
}

func (a filterScreenAdapter) view(m *model) string { return m.browse.Filter.View(m, m.width) }

func (a filterScreenAdapter) setSize(w, h int) { a.m.browse.Filter.SetSize(w, h) }

func (a filterScreenAdapter) helpBindings(m *model) []key.Binding {
	return m.browse.Filter.HelpBindings(m)
}

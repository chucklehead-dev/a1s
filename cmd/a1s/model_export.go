package main

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/mutate"
)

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
	cfg := m.mutate.Session.BulkWarnings
	if cfg.DismissedDefault {
		return false
	}
	return len(m.browse.List.IDs) >= cfg.InitialThreshold
}

func (m *model) startPrefetchAll() tea.Cmd {
	m.browse.List.FillAll = m.activeGroupScopeID == ""
	details := m.browse.List.EnsureAllDetails(m)
	m.spinnerActive = m.spinnerActive || (m.fetch != nil && !m.fetch.Idle())
	var more tea.Cmd
	if m.activeGroupScopeID == "" {
		more = m.browse.List.MaybeFillPages(m)
	}
	if more == nil {
		if m.activeGroupScopeID == "" && m.browse.List.NextToken != nil {
			m.status = "prefetch will continue after the current page load"
		} else if len(m.browse.List.IDs) == 0 {
			m.browse.List.FillAll = false
			m.status = "no loaded resources to prefetch"
		} else {
			m.browse.List.FillAll = false
			m.status = "prefetch queued for " + mutate.Pluralize(len(m.browse.List.IDs), "loaded row")
		}
		return details
	}
	m.status = "prefetching all resource pages"
	return tea.Batch(details, more)
}

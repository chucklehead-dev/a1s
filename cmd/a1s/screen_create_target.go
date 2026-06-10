package main

import (
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	tuipalette "github.com/chucklehead-dev/a1s/internal/tui/palette"
)

type createTargetScreen struct {
	list tuipalette.Model
}

type createTargetItem struct {
	scope    browseScope
	alias    string
	identity string
	region   string
}

func (i createTargetItem) Title() string {
	if strings.TrimSpace(i.alias) != "" {
		return i.alias
	}
	return i.scope.CacheKey()
}

func (i createTargetItem) Description() string {
	parts := make([]string, 0, 2)
	if strings.TrimSpace(i.identity) != "" {
		parts = append(parts, i.identity)
	}
	if strings.TrimSpace(i.region) != "" {
		parts = append(parts, i.region)
	}
	return strings.Join(parts, " · ")
}

func (i createTargetItem) FilterValue() string {
	return strings.Join([]string{i.Title(), i.identity, i.region}, " ")
}

func newCreateTargetScreen() createTargetScreen {
	return createTargetScreen{list: tuipalette.New(tuipalette.Options{
		Title:           "Create in RegionScope",
		ShowDescription: true,
		Filterable:      true,
		Styles:          theme.CompactListStyles(),
	})}
}

func (s *createTargetScreen) open(m *model) tea.Cmd {
	items := make([]list.Item, 0, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		scope := resourceContextBrowseScope(member.id())
		origin := m.originForScope(scope)
		items = append(items, createTargetItem{
			scope:    scope,
			alias:    origin.Context,
			identity: origin.Identity,
			region:   origin.Region,
		})
	}
	s.list.Select(0)
	return s.list.SetItems(items)
}

func (s *createTargetScreen) setSize(w, h int) { s.list.SetSize(w, h) }

func (s *createTargetScreen) update(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			if s.list.SettingFilter() {
				break
			}
			if it, ok := s.list.SelectedItem().(createTargetItem); ok {
				m.closeOverlay()
				return m.openCreateForScope(it.scope)
			}
			return nil
		case "esc":
			if s.list.SettingFilter() {
				break
			}
			return m.goBack()
		}
	}

	return s.list.Update(msg)
}

func (s *createTargetScreen) view(m *model) string {
	if len(s.list.Items()) == 0 {
		return dimStyle.Render("no region scopes available")
	}
	return s.list.View()
}

func (s *createTargetScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down, m.browse.Session.Keys.Select, m.browse.Session.Keys.Back, appkeys.ListFilter}
}

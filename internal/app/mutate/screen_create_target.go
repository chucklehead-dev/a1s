package mutate

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	tuipalette "github.com/chucklehead-dev/a1s/internal/tui/palette"
)

// CreateTargetScreen is the member-scope picker a group create starts with.
type CreateTargetScreen struct {
	list tuipalette.Model
}

type createTargetItem struct {
	scope    browse.Scope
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

func NewCreateTargetScreen() CreateTargetScreen {
	return CreateTargetScreen{list: tuipalette.New(tuipalette.Options{
		Title:           "Create in RegionScope",
		ShowDescription: true,
		Filterable:      true,
		Styles:          theme.CompactListStyles(),
	})}
}

// Open seeds the picker from the active group's member scopes.
func (s *CreateTargetScreen) Open(h Host) tea.Cmd {
	members := h.GroupMembers()
	items := make([]list.Item, 0, len(members))
	for _, scope := range members {
		origin := h.Origin(scope)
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

func (s *CreateTargetScreen) SetSize(w, h int) { s.list.SetSize(w, h) }

// SettingFilter reports whether the picker's filter prompt captures text
// entry (the registry's text-entry gate).
func (s *CreateTargetScreen) SettingFilter() bool { return s.list.SettingFilter() }

// ItemCount and Select expose the picker list to whole-model tests.
func (s *CreateTargetScreen) ItemCount() int { return len(s.list.Items()) }

func (s *CreateTargetScreen) Select(i int) { s.list.Select(i) }

// UpdateCreateTarget drives the picker. It lives on Component because enter
// hands off to OpenCreateForScope.
func (c *Component) UpdateCreateTarget(h Host, msg tea.Msg) tea.Cmd {
	s := &c.CreateTarget
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			if s.list.SettingFilter() {
				break
			}
			if it, ok := s.list.SelectedItem().(createTargetItem); ok {
				h.CloseOverlay()
				return c.OpenCreateForScope(h, it.scope)
			}
			return nil
		case "esc":
			if s.list.SettingFilter() {
				break
			}
			return h.GoBack()
		}
	}

	return s.list.Update(msg)
}

func (s *CreateTargetScreen) View(h Host) string {
	if len(s.list.Items()) == 0 {
		return h.Session().Styles.Dim.Render("no region scopes available")
	}
	return s.list.View()
}

func (s *CreateTargetScreen) HelpBindings(h Host) []key.Binding {
	km := h.Session().Keys
	return []key.Binding{km.Up, km.Down, km.Select, km.Back, keys.ListFilter}
}

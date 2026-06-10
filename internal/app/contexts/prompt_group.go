package contexts

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (c *Component) groupPromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.Group,
		title:        "Create Group Scope",
		footer:       "enter create | esc cancel",
		cancelStatus: "group creation cancelled",
		onCancel:     func() { s.GroupIDs = nil },
		fields:       []formPromptField{{name: GroupAliasField, label: "Alias"}},
		submit:       c.submitGroup,
	}
}

func (c *Component) updateGroupPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.groupPromptSpec())
}

func (c *Component) openGroupPrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	ids := s.selectedRegionScopeIDs()
	if len(ids) == 0 {
		h.SetStatus("⚠ mark or select region scopes to group")
		return nil
	}
	if len(c.Issues) > 0 {
		h.SetStatus("⚠ fix scope config before creating groups")
		return nil
	}
	s.Mode = TableModeGroupPrompt
	s.GroupIDs = ids
	s.Forms.Group.SetValue(GroupAliasField, "")
	h.SetStatus("")
	return s.Forms.Group.Focus(GroupAliasField)
}

func (c *Component) groupPromptView(h Host) string {
	s := &c.Table
	_ = s
	return strings.Join([]string{
		c.Session.Styles.Accent.Render("Create Group Scope"),
		"",
		c.Session.Styles.Dim.Render("Members"),
		strings.Join(resourceContextAliases(c, h, s.GroupIDs), ", "),
		"",
		c.Session.Styles.Dim.Render("Alias"),
		s.Forms.Group.InputView(GroupAliasField),
		"",
		c.Session.Styles.Dim.Render("enter create | esc cancel"),
	}, "\n")
}

func (s *TableScreen) selectedRegionScopeIDs() []config.RegionScopeID {
	if s.Kind != TableResources {
		return nil
	}
	if s.Marks.Count() > 0 {
		ids := make([]config.RegionScopeID, 0, s.Marks.Count())
		for _, ref := range s.Target {
			if !s.Marks.Marked(ref) {
				continue
			}
			if ref.Kind == config.ScopeKindRegion {
				ids = append(ids, config.RegionScopeID(ref.ID))
			}
		}
		return ids
	}
	cursor := s.Tbl.Cursor()
	if cursor < 0 || cursor >= len(s.Target) {
		return nil
	}
	ref := s.Target[cursor]
	if ref.Kind != config.ScopeKindRegion {
		return nil
	}
	return []config.RegionScopeID{config.RegionScopeID(ref.ID)}
}

func (c *Component) submitGroup(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	alias := strings.TrimSpace(s.Forms.Group.Value(GroupAliasField))
	if alias == "" {
		h.SetStatus("⚠ group alias is required")
		return nil
	}
	if _, exists := c.Index.ScopeByAlias(alias); exists {
		h.SetStatus("⚠ scope alias already exists: " + alias)
		return nil
	}
	id := NewGroupScopeID(alias, (*h.Config()))
	group := config.GroupScope{
		ID:             id,
		Alias:          alias,
		RegionScopeIDs: append([]config.RegionScopeID(nil), s.GroupIDs...),
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		cfg.GroupScopes = append(cfg.GroupScopes, group)
		cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
			Alias:     alias,
			OwnerKind: config.AliasOwnerGroupScope,
			OwnerID:   string(id),
		})
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create group: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	s.GroupIDs = nil
	s.Forms.Group.Blur()
	_ = c.open(h, TableResources)
	h.SetStatus(fmt.Sprintf("created group scope %s from %d region scope(s)", alias, len(group.RegionScopeIDs)))
	return nil
}

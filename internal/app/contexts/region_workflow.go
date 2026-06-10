package contexts

import (
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	loadprogress "github.com/chucklehead-dev/a1s/internal/app/progress"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

type RegionScopeFlow struct {
	CredentialIDs   []config.CredentialID
	CredentialRows  []table.Row
	CredentialTbl   tableview.Model[config.CredentialID]
	SelectedCred    config.CredentialID
	SelectedCreds   []config.CredentialID
	CredentialAlias string
	Fingerprint     string
	Fingerprints    map[config.CredentialID]string
	RegionSources   map[string][]config.CredentialID
	Load            loadprogress.Tracker
	Regions         []RegionItem
	RegionTbl       tableview.Model[string]
	Err             string
}

func newRegionScopeFlow() RegionScopeFlow {
	return RegionScopeFlow{
		CredentialTbl: newAppTableView[config.CredentialID](),
		RegionTbl:     newAppTableView[string](),
	}
}

func (f *RegionScopeFlow) reset() {
	*f = newRegionScopeFlow()
}

func (c *Component) openResourceCredentialSelect(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	return s.RegionFlow.openCredentialSelect(c, h)
}

func (f *RegionScopeFlow) openCredentialSelect(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 || c.Runtime == nil {
		h.SetStatus("⚠ fix scope config before creating region scopes")
		return nil
	}
	s.Mode = TableModeResourceCredentialSelect
	f.CredentialIDs = make([]config.CredentialID, 0, len(h.Config().Credentials))
	rows := make([]table.Row, 0, len(h.Config().Credentials))
	for _, credential := range h.Config().Credentials {
		if credential.Provider == config.CredentialProviderSSORegistration {
			continue
		}
		f.CredentialIDs = append(f.CredentialIDs, credential.ID)
		rows = append(rows, table.Row{
			firstNonEmpty(credential.Alias, string(credential.ID)),
			credentialContextParent(c, h, credential),
			string(credential.Provider),
			credentialContextDetails(c, h, credential),
		})
	}
	if len(f.CredentialIDs) == 0 {
		h.SetStatus("⚠ create an AWS-resolving credential before creating region scopes")
		return nil
	}
	f.CredentialTbl = newAppTableView[config.CredentialID]()
	if s.h < 1 {
		f.CredentialTbl.SetSize(s.w, 1)
	} else {
		f.CredentialTbl.SetSize(s.w, s.h)
	}
	f.SelectedCred = ""
	f.SelectedCreds = nil
	f.CredentialRows = rows
	f.CredentialAlias = ""
	f.Fingerprint = ""
	f.Fingerprints = nil
	f.RegionSources = nil
	f.Load.Reset()
	f.Regions = nil
	f.RegionTbl = newAppTableView[string]()
	f.Err = ""
	f.rebuildCredentialRows(s)
	f.CredentialTbl.SetCursor(0)
	h.SetStatus("")
	return nil
}

func (f *RegionScopeFlow) rebuildCredentialRows(s *TableScreen) {
	rows := make([]table.Row, 0, len(f.CredentialRows))
	keys := make([]config.CredentialID, 0, len(f.CredentialRows))
	for i, row := range f.CredentialRows {
		mark := ""
		if i < len(f.CredentialIDs) && f.CredentialTbl.Marked(f.CredentialIDs[i]) {
			mark = "*"
		}
		out := append(table.Row{mark}, row...)
		rows = append(rows, out)
		if i < len(f.CredentialIDs) {
			keys = append(keys, f.CredentialIDs[i])
		}
	}
	f.CredentialTbl.SetData(s.resCredentialColumns(), rows, keys)
}

func (c *Component) updateRegionScopeFlow(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return s.RegionFlow.update(c, h, msg)
}

func (f *RegionScopeFlow) update(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch s.Mode {
	case TableModeResourceCredentialSelect:
		return f.updateCredentialSelect(c, h, msg)
	case TableModeResourceRegionPicker:
		return f.updateRegionPicker(c, h, msg)
	default:
		return nil
	}
}

func (f *RegionScopeFlow) updateCredentialSelect(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case browse.MarkRangeKey(km):
			f.markCredentialRangeToCursor(s)
			return nil
		case browse.ClearMarksKey(km):
			f.clearCredentialMarks(s)
			return nil
		case browse.ToggleMarkKey(km):
			f.toggleCurrentCredentialMark(s)
			return nil
		}
		switch km.String() {
		case "enter":
			ids := f.selectedCredentialIDs()
			if len(ids) == 0 {
				return nil
			}
			return f.openRegionPicker(c, h, ids)
		case "esc":
			s.Mode = TableModeTable
			_ = c.open(h, TableResources)
			h.SetStatus("region scope creation cancelled")
			return nil
		}
	}
	var cmd tea.Cmd
	cmd = f.CredentialTbl.Update(msg)
	return cmd
}

func (f *RegionScopeFlow) selectedCredentialIDs() []config.CredentialID {
	return f.CredentialTbl.MarkedOrSelected(selectableResourceCredential)
}

func (f *RegionScopeFlow) toggleCurrentCredentialMark(s *TableScreen) {
	if f.CredentialTbl.ToggleMark(selectableResourceCredential) {
		f.rebuildCredentialRows(s)
	}
}

func (f *RegionScopeFlow) markCredentialRangeToCursor(s *TableScreen) {
	if f.CredentialTbl.MarkRange(selectableResourceCredential) {
		f.rebuildCredentialRows(s)
	}
}

func (f *RegionScopeFlow) clearCredentialMarks(s *TableScreen) {
	if f.CredentialTbl.ClearMarks() {
		f.rebuildCredentialRows(s)
	}
}

func selectableResourceCredential(_ int, id config.CredentialID) bool {
	return id != ""
}

// OpenResourceRegionPicker opens the region picker for the given credentials
// (the credential challenge's retry path re-enters here).
func (c *Component) OpenResourceRegionPicker(h Host, ids []config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	return s.RegionFlow.openRegionPicker(c, h, ids)
}

func (f *RegionScopeFlow) openRegionPicker(c *Component, h Host, ids []config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	s.Mode = TableModeResourceRegionPicker
	f.SelectedCred = ""
	if len(ids) == 1 {
		f.SelectedCred = ids[0]
	}
	f.SelectedCreds = append([]config.CredentialID(nil), ids...)
	f.CredentialAlias = resourceCredentialSelectionLabel(c, h, ids)
	f.Fingerprints = make(map[config.CredentialID]string, len(ids))
	f.Fingerprint = ""
	f.RegionTbl = newAppTableView[string]()
	if s.h < 1 {
		f.RegionTbl.SetSize(s.w, 1)
	} else {
		f.RegionTbl.SetSize(s.w, s.h)
	}
	f.RegionSources = make(map[string][]config.CredentialID)
	f.Load.Reset()
	f.Err = ""
	f.setRegionRows(s, nil)
	cmds := make([]tea.Cmd, 0, len(ids)+1)
	for _, id := range ids {
		fingerprint := CredentialContextFingerprint((*h.Config()), id)
		f.Fingerprints[id] = fingerprint
		if len(ids) == 1 {
			f.Fingerprint = fingerprint
		}
		if cached, ok := c.Session.ScopeCache.GetCredentialRegions(string(id), fingerprint); ok {
			f.addRegionItems(&c.Table, id, RegionItemsFromCache(cached))
		}
		f.Load.Begin(1)
		cmds = append(cmds, LoadCredentialRegionsCmd(id, fingerprint, c.Runtime.Resolver(), c.regionListerFor, c.Session.ScopeCache))
	}
	f.RegionTbl.SetCursor(0)
	h.SetStatus("")
	return tea.Batch(append([]tea.Cmd{h.SetBusy(true)}, cmds...)...)
}

func (f *RegionScopeFlow) updateRegionPicker(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch msg := msg.(type) {
	case CredentialRegionsLoadedMsg:
		if !f.fingerprintMatches(msg.CredentialContextID, msg.Fingerprint) {
			return nil
		}
		f.finishLoad(c, h)
		f.Err = ""
		f.addRegionItems(&c.Table, msg.CredentialContextID, msg.Items)
		return nil
	case CredentialRegionsLoadErrMsg:
		if !f.fingerprintMatches(msg.CredentialContextID, msg.Fingerprint) {
			return nil
		}
		f.finishLoad(c, h)
		if c.OpenCredentialChallenge(h, msg.Err, ChallengeRetry{
			Kind:         RetryResourceRegions,
			CredentialID: msg.CredentialContextID,
		}) {
			return nil
		}
		f.Err = awserror.Format(msg.Err)
		if len(f.Regions) > 0 {
			h.SetStatus("⚠ could not refresh regions; using cached regions")
		}
		return nil
	case tea.KeyPressMsg:
		switch {
		case browse.MarkRangeKey(msg):
			f.markRegionRangeToCursor(s)
			return nil
		case browse.ClearMarksKey(msg):
			f.clearRegionMarks(s)
			return nil
		case browse.ToggleMarkKey(msg):
			f.toggleCurrentRegionMark(s)
			return nil
		}
		switch msg.String() {
		case "enter":
			return f.submitSelectedRegions(c, h)
		case "esc":
			return f.openCredentialSelect(c, h)
		}
	}
	var cmd tea.Cmd
	cmd = f.RegionTbl.Update(msg)
	return cmd
}

func (f *RegionScopeFlow) finishLoad(c *Component, h Host) {
	f.Load.Finish()
	_ = h.SetBusy(f.Load.Active())
}

func (f *RegionScopeFlow) fingerprintMatches(id config.CredentialID, fingerprint string) bool {
	if len(f.Fingerprints) > 0 {
		return fingerprint == f.Fingerprints[id]
	}
	return id == f.SelectedCred && fingerprint == f.Fingerprint
}

func (f *RegionScopeFlow) setRegionRows(s *TableScreen, items []RegionItem) {
	f.Regions = dedupeRegionItems(items)
	f.rebuildRegionRows(s)
}

// AddResourceRegionItems merges streamed region rows into the picker (tests
// inject batches directly).
func (s *TableScreen) AddResourceRegionItems(id config.CredentialID, items []RegionItem) {
	s.RegionFlow.addRegionItems(s, id, items)
}

func (f *RegionScopeFlow) addRegionItems(s *TableScreen, id config.CredentialID, items []RegionItem) {
	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		if !containsCredentialID(f.RegionSources[name], id) {
			f.RegionSources[name] = append(f.RegionSources[name], id)
		}
	}
	regions := make([]RegionItem, 0, len(f.RegionSources))
	for name := range f.RegionSources {
		regions = append(regions, RegionItem{Name: name})
	}
	f.setRegionRows(s, regions)
}

func dedupeRegionItems(items []RegionItem) []RegionItem {
	out := make([]RegionItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item.Name = strings.TrimSpace(item.Name)
		if item.Name == "" {
			continue
		}
		if _, ok := seen[item.Name]; ok {
			continue
		}
		seen[item.Name] = struct{}{}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func (f *RegionScopeFlow) rebuildRegionRows(s *TableScreen) {
	rows := make([]table.Row, 0, len(f.Regions))
	keys := make([]string, 0, len(f.Regions))
	for _, item := range f.Regions {
		key := strings.TrimSpace(item.Name)
		mark := ""
		if f.RegionTbl.Marked(key) {
			mark = "*"
		}
		rows = append(rows, table.Row{mark, item.Name})
		keys = append(keys, key)
	}
	f.RegionTbl.SetData(s.resRegionColumns(), rows, keys)
}

func (f *RegionScopeFlow) toggleCurrentRegionMark(s *TableScreen) {
	if f.RegionTbl.ToggleMark(selectableResourceRegion) {
		f.rebuildRegionRows(s)
	}
}

func (f *RegionScopeFlow) markRegionRangeToCursor(s *TableScreen) {
	if f.RegionTbl.MarkRange(selectableResourceRegion) {
		f.rebuildRegionRows(s)
	}
}

func (f *RegionScopeFlow) clearRegionMarks(s *TableScreen) {
	if f.RegionTbl.ClearMarks() {
		f.rebuildRegionRows(s)
	}
}

func selectableResourceRegion(_ int, region string) bool {
	return strings.TrimSpace(region) != ""
}

func (f *RegionScopeFlow) selectedRegions() []string {
	return f.RegionTbl.MarkedOrSelected(selectableResourceRegion)
}

func (f *RegionScopeFlow) submitSelectedRegions(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	regions := f.selectedRegions()
	if len(regions) == 0 {
		h.SetStatus("⚠ mark or select region rows to create")
		return nil
	}
	return f.createRegionScopes(c, h, regions)
}

type regionScopeCreatePlan struct {
	credentialID config.CredentialID
	region       string
	alias        string
}

func (f *RegionScopeFlow) createRegionScopes(c *Component, h Host, regions []string) tea.Cmd {
	s := &c.Table
	_ = s
	plans := f.createPlans(c, h, regions)
	if len(plans) == 0 {
		h.SetStatus("⚠ no selected credential/region pairs are valid")
		return nil
	}
	aliases := make([]string, 0, len(plans)+1)
	for _, plan := range plans {
		aliases = append(aliases, plan.alias)
	}
	if conflict := FirstTargetAliasConflict(c.Index, aliases); conflict != "" {
		h.SetStatus("⚠ scope alias already exists: " + conflict)
		return nil
	}
	groupAlias := ""
	if len(plans) > 1 {
		groupBase := f.CredentialAlias
		if len(f.SelectedCreds) > 1 {
			groupBase = "selected"
		}
		groupAlias = DefaultGroupAlias(groupBase, regions, c.Index)
		if _, exists := c.Index.ScopeByAlias(groupAlias); exists || ContainsString(aliases, groupAlias) {
			h.SetStatus("⚠ scope alias already exists: " + groupAlias)
			return nil
		}
	}

	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		members := make([]config.RegionScopeID, 0, len(plans))
		for _, plan := range plans {
			id := NewRegionScopeID(plan.alias, *cfg)
			cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
				ID:           id,
				Alias:        plan.alias,
				CredentialID: plan.credentialID,
				Region:       plan.region,
			})
			cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
				Alias:     plan.alias,
				OwnerKind: config.AliasOwnerRegionScope,
				OwnerID:   string(id),
			})
			members = append(members, id)
		}
		if groupAlias != "" {
			groupID := NewGroupScopeID(groupAlias, *cfg)
			cfg.GroupScopes = append(cfg.GroupScopes, config.GroupScope{
				ID:             groupID,
				Alias:          groupAlias,
				RegionScopeIDs: members,
			})
			cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
				Alias:     groupAlias,
				OwnerKind: config.AliasOwnerGroupScope,
				OwnerID:   string(groupID),
			})
		}
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create region scopes: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	_ = c.open(h, TableResources)
	status := fmt.Sprintf("created %d region scope(s)", len(plans))
	if groupAlias != "" {
		status += " and group " + groupAlias
	}
	h.SetStatus(status)
	return nil
}

func (f *RegionScopeFlow) createPlans(c *Component, h Host, regions []string) []regionScopeCreatePlan {
	plans := make([]regionScopeCreatePlan, 0)
	for _, region := range regions {
		for _, credentialID := range f.RegionSources[region] {
			if !containsCredentialID(f.SelectedCreds, credentialID) {
				continue
			}
			credentialAlias := credentialAlias(c, h, credentialID)
			aliases := DefaultRegionScopeAliases(credentialAlias, []string{region})
			if len(aliases) == 0 {
				continue
			}
			plans = append(plans, regionScopeCreatePlan{
				credentialID: credentialID,
				region:       region,
				alias:        aliases[0],
			})
		}
	}
	return plans
}

func resourceCredentialSelectionLabel(c *Component, h Host, ids []config.CredentialID) string {
	if len(ids) == 0 {
		return ""
	}
	if len(ids) == 1 {
		return credentialAlias(c, h, ids[0])
	}
	return fmt.Sprintf("%d credentials", len(ids))
}

func containsCredentialID(ids []config.CredentialID, id config.CredentialID) bool {
	for _, existing := range ids {
		if existing == id {
			return true
		}
	}
	return false
}

func (c *Component) resourceContextFlowView(h Host) string {
	s := &c.Table
	_ = s
	return s.RegionFlow.view(c, h)
}

func (f *RegionScopeFlow) view(c *Component, _ Host) string {
	s := &c.Table
	if s.Mode == TableModeResourceCredentialSelect {
		return lipgloss.JoinVertical(lipgloss.Left,
			c.Session.Styles.Accent.Render("Choose Credential"),
			"",
			f.CredentialTbl.View(),
		)
	}
	if s.Mode == TableModeResourceRegionPicker {
		lines := []string{
			c.Session.Styles.Accent.Render("Create Region Scopes"),
			c.Session.Styles.Dim.Render("Credential: " + f.CredentialAlias),
		}
		if f.Load.Active() {
			lines = append(lines, c.Session.Styles.Dim.Render("refreshing enabled regions..."))
		}
		if f.Err != "" {
			lines = append(lines, c.Session.Styles.Err.Render("⚠ could not refresh regions: "+f.Err))
		}
		lines = append(lines, "", f.RegionTbl.View())
		if len(f.Regions) == 0 {
			lines = append(lines, c.Session.Styles.Dim.Render("no enabled regions available"))
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	return c.Session.Styles.Dim.Render("region scope creation cancelled")
}

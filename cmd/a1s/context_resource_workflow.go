package main

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

type contextRegionScopeFlow struct {
	credentialIDs   []config.CredentialID
	credentialRows  []table.Row
	credentialTbl   tableview.Model[config.CredentialID]
	selectedCred    config.CredentialID
	selectedCreds   []config.CredentialID
	credentialAlias string
	fingerprint     string
	fingerprints    map[config.CredentialID]string
	regionSources   map[string][]config.CredentialID
	load            loadProgress
	regions         []regionItem
	regionTbl       tableview.Model[string]
	err             string
}

func newContextRegionScopeFlow() contextRegionScopeFlow {
	return contextRegionScopeFlow{
		credentialTbl: newAppTableView[config.CredentialID](),
		regionTbl:     newAppTableView[string](),
	}
}

func (f *contextRegionScopeFlow) reset() {
	*f = newContextRegionScopeFlow()
}

func (s *contextTableScreen) openResourceCredentialSelect(m *model) tea.Cmd {
	if len(m.contextIssues) > 0 || m.contextRuntime == nil {
		m.status = "⚠ fix scope config before creating region scopes"
		return nil
	}
	s.mode = contextTableModeResourceCredentialSelect
	s.regionFlow.credentialIDs = make([]config.CredentialID, 0, len(m.cfg.Credentials))
	rows := make([]table.Row, 0, len(m.cfg.Credentials))
	for _, credential := range m.cfg.Credentials {
		if credential.Provider == config.CredentialProviderSSORegistration {
			continue
		}
		s.regionFlow.credentialIDs = append(s.regionFlow.credentialIDs, credential.ID)
		rows = append(rows, table.Row{
			firstNonEmpty(credential.Alias, string(credential.ID)),
			credentialContextParent(m, credential),
			string(credential.Provider),
			credentialContextDetails(m, credential),
		})
	}
	if len(s.regionFlow.credentialIDs) == 0 {
		m.status = "⚠ create an AWS-resolving credential before creating region scopes"
		return nil
	}
	s.regionFlow.credentialTbl = newAppTableView[config.CredentialID]()
	if s.h < 1 {
		s.regionFlow.credentialTbl.SetSize(s.w, 1)
	} else {
		s.regionFlow.credentialTbl.SetSize(s.w, s.h)
	}
	s.regionFlow.selectedCred = ""
	s.regionFlow.selectedCreds = nil
	s.regionFlow.credentialRows = rows
	s.regionFlow.credentialAlias = ""
	s.regionFlow.fingerprint = ""
	s.regionFlow.fingerprints = nil
	s.regionFlow.regionSources = nil
	s.regionFlow.load.Reset()
	s.regionFlow.regions = nil
	s.regionFlow.regionTbl = newAppTableView[string]()
	s.regionFlow.err = ""
	s.rebuildResourceCredentialRows()
	s.regionFlow.credentialTbl.SetCursor(0)
	m.status = ""
	return nil
}

func (s *contextTableScreen) rebuildResourceCredentialRows() {
	rows := make([]table.Row, 0, len(s.regionFlow.credentialRows))
	keys := make([]config.CredentialID, 0, len(s.regionFlow.credentialRows))
	for i, row := range s.regionFlow.credentialRows {
		mark := ""
		if i < len(s.regionFlow.credentialIDs) && s.regionFlow.credentialTbl.Marked(s.regionFlow.credentialIDs[i]) {
			mark = "*"
		}
		out := append(table.Row{mark}, row...)
		rows = append(rows, out)
		if i < len(s.regionFlow.credentialIDs) {
			keys = append(keys, s.regionFlow.credentialIDs[i])
		}
	}
	s.regionFlow.credentialTbl.SetData(s.resCredentialColumns(), rows, keys)
}

func (s *contextTableScreen) updateRegionScopeFlow(m *model, msg tea.Msg) tea.Cmd {
	switch s.mode {
	case contextTableModeResourceCredentialSelect:
		return s.updateResourceCredentialSelect(m, msg)
	case contextTableModeResourceRegionPicker:
		return s.updateResourceRegionPicker(m, msg)
	default:
		return nil
	}
}

func (s *contextTableScreen) updateResourceCredentialSelect(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case resourceMarkRangeKey(km):
			s.markResourceCredentialRangeToCursor()
			return nil
		case resourceClearMarksKey(km):
			s.clearResourceCredentialMarks()
			return nil
		case resourceToggleMarkKey(km):
			s.toggleCurrentResourceCredentialMark()
			return nil
		}
		switch km.String() {
		case "enter":
			ids := s.selectedResourceCredentialIDs()
			if len(ids) == 0 {
				return nil
			}
			return s.openResourceRegionPicker(m, ids)
		case "esc":
			s.mode = contextTableModeTable
			_ = s.open(m, contextTableResources)
			m.status = "region scope creation cancelled"
			return nil
		}
	}
	var cmd tea.Cmd
	cmd = s.regionFlow.credentialTbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) selectedResourceCredentialIDs() []config.CredentialID {
	return s.regionFlow.credentialTbl.MarkedOrSelected(selectableResourceCredential)
}

func (s *contextTableScreen) toggleCurrentResourceCredentialMark() {
	if s.regionFlow.credentialTbl.ToggleMark(selectableResourceCredential) {
		s.rebuildResourceCredentialRows()
	}
}

func (s *contextTableScreen) markResourceCredentialRangeToCursor() {
	if s.regionFlow.credentialTbl.MarkRange(selectableResourceCredential) {
		s.rebuildResourceCredentialRows()
	}
}

func (s *contextTableScreen) clearResourceCredentialMarks() {
	if s.regionFlow.credentialTbl.ClearMarks() {
		s.rebuildResourceCredentialRows()
	}
}

func selectableResourceCredential(_ int, id config.CredentialID) bool {
	return id != ""
}

func (s *contextTableScreen) openResourceRegionPicker(m *model, ids []config.CredentialID) tea.Cmd {
	s.mode = contextTableModeResourceRegionPicker
	s.regionFlow.selectedCred = ""
	if len(ids) == 1 {
		s.regionFlow.selectedCred = ids[0]
	}
	s.regionFlow.selectedCreds = append([]config.CredentialID(nil), ids...)
	s.regionFlow.credentialAlias = resourceCredentialSelectionLabel(m, ids)
	s.regionFlow.fingerprints = make(map[config.CredentialID]string, len(ids))
	s.regionFlow.fingerprint = ""
	s.regionFlow.regionTbl = newAppTableView[string]()
	if s.h < 1 {
		s.regionFlow.regionTbl.SetSize(s.w, 1)
	} else {
		s.regionFlow.regionTbl.SetSize(s.w, s.h)
	}
	s.regionFlow.regionSources = make(map[string][]config.CredentialID)
	s.regionFlow.load.Reset()
	s.regionFlow.err = ""
	s.setResourceRegionRows(nil)
	cmds := make([]tea.Cmd, 0, len(ids)+1)
	for _, id := range ids {
		fingerprint := credentialContextFingerprint(m.cfg, id)
		s.regionFlow.fingerprints[id] = fingerprint
		if len(ids) == 1 {
			s.regionFlow.fingerprint = fingerprint
		}
		if cached, ok := m.scopeStore.GetCredentialRegions(string(id), fingerprint); ok {
			s.addResourceRegionItems(id, regionItemsFromCache(cached))
		}
		s.regionFlow.load.Begin(1)
		cmds = append(cmds, loadCredentialRegionsCmd(id, fingerprint, m.contextRuntime.resolver, m.regionListerForCredential, m.scopeStore))
	}
	s.regionFlow.regionTbl.SetCursor(0)
	m.status = ""
	m.spinnerActive = true
	return tea.Batch(append([]tea.Cmd{m.spinner.Tick}, cmds...)...)
}

func (s *contextTableScreen) updateResourceRegionPicker(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case credentialRegionsLoadedMsg:
		if !s.resourceRegionFingerprintMatches(msg.credentialContextID, msg.fingerprint) {
			return nil
		}
		s.finishResourceRegionLoad(m)
		s.regionFlow.err = ""
		s.addResourceRegionItems(msg.credentialContextID, msg.items)
		return nil
	case credentialRegionsLoadErrMsg:
		if !s.resourceRegionFingerprintMatches(msg.credentialContextID, msg.fingerprint) {
			return nil
		}
		s.finishResourceRegionLoad(m)
		if m.openCredentialChallengePrompt(msg.err, credentialChallengeRetry{
			kind:         credentialRetryResourceRegions,
			credentialID: msg.credentialContextID,
		}) {
			return nil
		}
		s.regionFlow.err = formatAWSError(msg.err)
		if len(s.regionFlow.regions) > 0 {
			m.status = "⚠ could not refresh regions; using cached regions"
		}
		return nil
	case tea.KeyPressMsg:
		switch {
		case resourceMarkRangeKey(msg):
			s.markResourceRegionRangeToCursor()
			return nil
		case resourceClearMarksKey(msg):
			s.clearResourceRegionMarks()
			return nil
		case resourceToggleMarkKey(msg):
			s.toggleCurrentResourceRegionMark()
			return nil
		}
		switch msg.String() {
		case "enter":
			return s.submitSelectedResourceRegions(m)
		case "esc":
			return s.openResourceCredentialSelect(m)
		}
	}
	var cmd tea.Cmd
	cmd = s.regionFlow.regionTbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) finishResourceRegionLoad(m *model) {
	s.regionFlow.load.Finish()
	m.spinnerActive = s.regionFlow.load.Active()
}

func (s *contextTableScreen) resourceRegionFingerprintMatches(id config.CredentialID, fingerprint string) bool {
	if len(s.regionFlow.fingerprints) > 0 {
		return fingerprint == s.regionFlow.fingerprints[id]
	}
	return id == s.regionFlow.selectedCred && fingerprint == s.regionFlow.fingerprint
}

func (s *contextTableScreen) setResourceRegionRows(items []regionItem) {
	s.regionFlow.regions = dedupeRegionItems(items)
	s.rebuildResourceRegionRows()
}

func (s *contextTableScreen) addResourceRegionItems(id config.CredentialID, items []regionItem) {
	for _, item := range items {
		name := strings.TrimSpace(item.name)
		if name == "" {
			continue
		}
		if !containsCredentialID(s.regionFlow.regionSources[name], id) {
			s.regionFlow.regionSources[name] = append(s.regionFlow.regionSources[name], id)
		}
	}
	regions := make([]regionItem, 0, len(s.regionFlow.regionSources))
	for name := range s.regionFlow.regionSources {
		regions = append(regions, regionItem{name: name})
	}
	s.setResourceRegionRows(regions)
}

func dedupeRegionItems(items []regionItem) []regionItem {
	out := make([]regionItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item.name = strings.TrimSpace(item.name)
		if item.name == "" {
			continue
		}
		if _, ok := seen[item.name]; ok {
			continue
		}
		seen[item.name] = struct{}{}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].name < out[j].name
	})
	return out
}

func (s *contextTableScreen) rebuildResourceRegionRows() {
	rows := make([]table.Row, 0, len(s.regionFlow.regions))
	keys := make([]string, 0, len(s.regionFlow.regions))
	for _, item := range s.regionFlow.regions {
		key := strings.TrimSpace(item.name)
		mark := ""
		if s.regionFlow.regionTbl.Marked(key) {
			mark = "*"
		}
		rows = append(rows, table.Row{mark, item.name})
		keys = append(keys, key)
	}
	s.regionFlow.regionTbl.SetData(s.resRegionColumns(), rows, keys)
}

func (s *contextTableScreen) toggleCurrentResourceRegionMark() {
	if s.regionFlow.regionTbl.ToggleMark(selectableResourceRegion) {
		s.rebuildResourceRegionRows()
	}
}

func (s *contextTableScreen) markResourceRegionRangeToCursor() {
	if s.regionFlow.regionTbl.MarkRange(selectableResourceRegion) {
		s.rebuildResourceRegionRows()
	}
}

func (s *contextTableScreen) clearResourceRegionMarks() {
	if s.regionFlow.regionTbl.ClearMarks() {
		s.rebuildResourceRegionRows()
	}
}

func selectableResourceRegion(_ int, region string) bool {
	return strings.TrimSpace(region) != ""
}

func (s *contextTableScreen) selectedResourceRegions() []string {
	return s.regionFlow.regionTbl.MarkedOrSelected(selectableResourceRegion)
}

func (s *contextTableScreen) submitSelectedResourceRegions(m *model) tea.Cmd {
	regions := s.selectedResourceRegions()
	if len(regions) == 0 {
		m.status = "⚠ mark or select region rows to create"
		return nil
	}
	return s.createRegionScopesForRegions(m, regions)
}

type regionScopeCreatePlan struct {
	credentialID config.CredentialID
	region       string
	alias        string
}

func (s *contextTableScreen) createRegionScopesForRegions(m *model, regions []string) tea.Cmd {
	plans := s.regionScopeCreatePlans(m, regions)
	if len(plans) == 0 {
		m.status = "⚠ no selected credential/region pairs are valid"
		return nil
	}
	aliases := make([]string, 0, len(plans)+1)
	for _, plan := range plans {
		aliases = append(aliases, plan.alias)
	}
	if conflict := firstTargetAliasConflict(m.contextIndex, aliases); conflict != "" {
		m.status = "⚠ scope alias already exists: " + conflict
		return nil
	}
	groupAlias := ""
	if len(plans) > 1 {
		groupBase := s.regionFlow.credentialAlias
		if len(s.regionFlow.selectedCreds) > 1 {
			groupBase = "selected"
		}
		groupAlias = defaultGroupAlias(groupBase, regions, m.contextIndex)
		if _, exists := m.contextIndex.ScopeByAlias(groupAlias); exists || containsString(aliases, groupAlias) {
			m.status = "⚠ scope alias already exists: " + groupAlias
			return nil
		}
	}

	oldResourceLen := len(m.cfg.RegionScopes)
	oldGroupLen := len(m.cfg.GroupScopes)
	oldReservationLen := len(m.cfg.ScopeAliasReservations)
	members := make([]config.RegionScopeID, 0, len(plans))
	for _, plan := range plans {
		id := newRegionScopeID(plan.alias, m.cfg)
		m.cfg.RegionScopes = append(m.cfg.RegionScopes, config.RegionScope{
			ID:           id,
			Alias:        plan.alias,
			CredentialID: plan.credentialID,
			Region:       plan.region,
		})
		m.cfg.ScopeAliasReservations = append(m.cfg.ScopeAliasReservations, config.ScopeAliasReservation{
			Alias:     plan.alias,
			OwnerKind: config.AliasOwnerRegionScope,
			OwnerID:   string(id),
		})
		members = append(members, id)
	}
	if groupAlias != "" {
		groupID := newGroupScopeID(groupAlias, m.cfg)
		m.cfg.GroupScopes = append(m.cfg.GroupScopes, config.GroupScope{
			ID:             groupID,
			Alias:          groupAlias,
			RegionScopeIDs: members,
		})
		m.cfg.ScopeAliasReservations = append(m.cfg.ScopeAliasReservations, config.ScopeAliasReservation{
			Alias:     groupAlias,
			OwnerKind: config.AliasOwnerGroupScope,
			OwnerID:   string(groupID),
		})
	}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.RegionScopes = m.cfg.RegionScopes[:oldResourceLen]
		m.cfg.GroupScopes = m.cfg.GroupScopes[:oldGroupLen]
		m.cfg.ScopeAliasReservations = m.cfg.ScopeAliasReservations[:oldReservationLen]
		m.status = "⚠ could not create region scopes: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	_ = s.open(m, contextTableResources)
	m.status = fmt.Sprintf("created %d region scope(s)", len(plans))
	if groupAlias != "" {
		m.status += " and group " + groupAlias
	}
	return nil
}

func (s *contextTableScreen) regionScopeCreatePlans(m *model, regions []string) []regionScopeCreatePlan {
	plans := make([]regionScopeCreatePlan, 0)
	for _, region := range regions {
		for _, credentialID := range s.regionFlow.regionSources[region] {
			if !containsCredentialID(s.regionFlow.selectedCreds, credentialID) {
				continue
			}
			credentialAlias := credentialAlias(m, credentialID)
			aliases := defaultRegionScopeAliases(credentialAlias, []string{region})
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

func resourceCredentialSelectionLabel(m *model, ids []config.CredentialID) string {
	if len(ids) == 0 {
		return ""
	}
	if len(ids) == 1 {
		return credentialAlias(m, ids[0])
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

func (s *contextTableScreen) resourceContextFlowView(m *model) string {
	if s.mode == contextTableModeResourceCredentialSelect {
		return lipgloss.JoinVertical(lipgloss.Left,
			accentStyle.Render("Choose Credential"),
			"",
			s.regionFlow.credentialTbl.View(),
		)
	}
	if s.mode == contextTableModeResourceRegionPicker {
		lines := []string{
			accentStyle.Render("Create Region Scopes"),
			dimStyle.Render("Credential: " + s.regionFlow.credentialAlias),
		}
		if s.regionFlow.load.Active() {
			lines = append(lines, dimStyle.Render("refreshing enabled regions..."))
		}
		if s.regionFlow.err != "" {
			lines = append(lines, errStyle.Render("⚠ could not refresh regions: "+s.regionFlow.err))
		}
		lines = append(lines, "", s.regionFlow.regionTbl.View())
		if len(s.regionFlow.regions) == 0 {
			lines = append(lines, dimStyle.Render("no enabled regions available"))
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	return dimStyle.Render("region scope creation cancelled")
}

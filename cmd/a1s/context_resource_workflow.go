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
	return s.regionFlow.openCredentialSelect(s, m)
}

func (f *contextRegionScopeFlow) openCredentialSelect(s *contextTableScreen, m *model) tea.Cmd {
	if len(m.contextIssues) > 0 || m.contextRuntime == nil {
		m.status = "⚠ fix scope config before creating region scopes"
		return nil
	}
	s.mode = contextTableModeResourceCredentialSelect
	f.credentialIDs = make([]config.CredentialID, 0, len(m.cfg.Credentials))
	rows := make([]table.Row, 0, len(m.cfg.Credentials))
	for _, credential := range m.cfg.Credentials {
		if credential.Provider == config.CredentialProviderSSORegistration {
			continue
		}
		f.credentialIDs = append(f.credentialIDs, credential.ID)
		rows = append(rows, table.Row{
			firstNonEmpty(credential.Alias, string(credential.ID)),
			credentialContextParent(m, credential),
			string(credential.Provider),
			credentialContextDetails(m, credential),
		})
	}
	if len(f.credentialIDs) == 0 {
		m.status = "⚠ create an AWS-resolving credential before creating region scopes"
		return nil
	}
	f.credentialTbl = newAppTableView[config.CredentialID]()
	if s.h < 1 {
		f.credentialTbl.SetSize(s.w, 1)
	} else {
		f.credentialTbl.SetSize(s.w, s.h)
	}
	f.selectedCred = ""
	f.selectedCreds = nil
	f.credentialRows = rows
	f.credentialAlias = ""
	f.fingerprint = ""
	f.fingerprints = nil
	f.regionSources = nil
	f.load.Reset()
	f.regions = nil
	f.regionTbl = newAppTableView[string]()
	f.err = ""
	f.rebuildCredentialRows(s)
	f.credentialTbl.SetCursor(0)
	m.status = ""
	return nil
}

func (f *contextRegionScopeFlow) rebuildCredentialRows(s *contextTableScreen) {
	rows := make([]table.Row, 0, len(f.credentialRows))
	keys := make([]config.CredentialID, 0, len(f.credentialRows))
	for i, row := range f.credentialRows {
		mark := ""
		if i < len(f.credentialIDs) && f.credentialTbl.Marked(f.credentialIDs[i]) {
			mark = "*"
		}
		out := append(table.Row{mark}, row...)
		rows = append(rows, out)
		if i < len(f.credentialIDs) {
			keys = append(keys, f.credentialIDs[i])
		}
	}
	f.credentialTbl.SetData(s.resCredentialColumns(), rows, keys)
}

func (s *contextTableScreen) updateRegionScopeFlow(m *model, msg tea.Msg) tea.Cmd {
	return s.regionFlow.update(s, m, msg)
}

func (f *contextRegionScopeFlow) update(s *contextTableScreen, m *model, msg tea.Msg) tea.Cmd {
	switch s.mode {
	case contextTableModeResourceCredentialSelect:
		return f.updateCredentialSelect(s, m, msg)
	case contextTableModeResourceRegionPicker:
		return f.updateRegionPicker(s, m, msg)
	default:
		return nil
	}
}

func (f *contextRegionScopeFlow) updateCredentialSelect(s *contextTableScreen, m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case resourceMarkRangeKey(km):
			f.markCredentialRangeToCursor(s)
			return nil
		case resourceClearMarksKey(km):
			f.clearCredentialMarks(s)
			return nil
		case resourceToggleMarkKey(km):
			f.toggleCurrentCredentialMark(s)
			return nil
		}
		switch km.String() {
		case "enter":
			ids := f.selectedCredentialIDs()
			if len(ids) == 0 {
				return nil
			}
			return f.openRegionPicker(s, m, ids)
		case "esc":
			s.mode = contextTableModeTable
			_ = s.open(m, contextTableResources)
			m.status = "region scope creation cancelled"
			return nil
		}
	}
	var cmd tea.Cmd
	cmd = f.credentialTbl.Update(msg)
	return cmd
}

func (f *contextRegionScopeFlow) selectedCredentialIDs() []config.CredentialID {
	return f.credentialTbl.MarkedOrSelected(selectableResourceCredential)
}

func (f *contextRegionScopeFlow) toggleCurrentCredentialMark(s *contextTableScreen) {
	if f.credentialTbl.ToggleMark(selectableResourceCredential) {
		f.rebuildCredentialRows(s)
	}
}

func (f *contextRegionScopeFlow) markCredentialRangeToCursor(s *contextTableScreen) {
	if f.credentialTbl.MarkRange(selectableResourceCredential) {
		f.rebuildCredentialRows(s)
	}
}

func (f *contextRegionScopeFlow) clearCredentialMarks(s *contextTableScreen) {
	if f.credentialTbl.ClearMarks() {
		f.rebuildCredentialRows(s)
	}
}

func selectableResourceCredential(_ int, id config.CredentialID) bool {
	return id != ""
}

func (s *contextTableScreen) openResourceRegionPicker(m *model, ids []config.CredentialID) tea.Cmd {
	return s.regionFlow.openRegionPicker(s, m, ids)
}

func (f *contextRegionScopeFlow) openRegionPicker(s *contextTableScreen, m *model, ids []config.CredentialID) tea.Cmd {
	s.mode = contextTableModeResourceRegionPicker
	f.selectedCred = ""
	if len(ids) == 1 {
		f.selectedCred = ids[0]
	}
	f.selectedCreds = append([]config.CredentialID(nil), ids...)
	f.credentialAlias = resourceCredentialSelectionLabel(m, ids)
	f.fingerprints = make(map[config.CredentialID]string, len(ids))
	f.fingerprint = ""
	f.regionTbl = newAppTableView[string]()
	if s.h < 1 {
		f.regionTbl.SetSize(s.w, 1)
	} else {
		f.regionTbl.SetSize(s.w, s.h)
	}
	f.regionSources = make(map[string][]config.CredentialID)
	f.load.Reset()
	f.err = ""
	f.setRegionRows(s, nil)
	cmds := make([]tea.Cmd, 0, len(ids)+1)
	for _, id := range ids {
		fingerprint := credentialContextFingerprint(m.cfg, id)
		f.fingerprints[id] = fingerprint
		if len(ids) == 1 {
			f.fingerprint = fingerprint
		}
		if cached, ok := m.scopeStore.GetCredentialRegions(string(id), fingerprint); ok {
			f.addRegionItems(s, id, regionItemsFromCache(cached))
		}
		f.load.Begin(1)
		cmds = append(cmds, loadCredentialRegionsCmd(id, fingerprint, m.contextRuntime.resolver, m.regionListerForCredential, m.scopeStore))
	}
	f.regionTbl.SetCursor(0)
	m.status = ""
	m.spinnerActive = true
	return tea.Batch(append([]tea.Cmd{m.spinner.Tick}, cmds...)...)
}

func (f *contextRegionScopeFlow) updateRegionPicker(s *contextTableScreen, m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case credentialRegionsLoadedMsg:
		if !f.fingerprintMatches(msg.credentialContextID, msg.fingerprint) {
			return nil
		}
		f.finishLoad(m)
		f.err = ""
		f.addRegionItems(s, msg.credentialContextID, msg.items)
		return nil
	case credentialRegionsLoadErrMsg:
		if !f.fingerprintMatches(msg.credentialContextID, msg.fingerprint) {
			return nil
		}
		f.finishLoad(m)
		if m.openCredentialChallengePrompt(msg.err, credentialChallengeRetry{
			kind:         credentialRetryResourceRegions,
			credentialID: msg.credentialContextID,
		}) {
			return nil
		}
		f.err = formatAWSError(msg.err)
		if len(f.regions) > 0 {
			m.status = "⚠ could not refresh regions; using cached regions"
		}
		return nil
	case tea.KeyPressMsg:
		switch {
		case resourceMarkRangeKey(msg):
			f.markRegionRangeToCursor(s)
			return nil
		case resourceClearMarksKey(msg):
			f.clearRegionMarks(s)
			return nil
		case resourceToggleMarkKey(msg):
			f.toggleCurrentRegionMark(s)
			return nil
		}
		switch msg.String() {
		case "enter":
			return f.submitSelectedRegions(s, m)
		case "esc":
			return f.openCredentialSelect(s, m)
		}
	}
	var cmd tea.Cmd
	cmd = f.regionTbl.Update(msg)
	return cmd
}

func (f *contextRegionScopeFlow) finishLoad(m *model) {
	f.load.Finish()
	m.spinnerActive = f.load.Active()
}

func (f *contextRegionScopeFlow) fingerprintMatches(id config.CredentialID, fingerprint string) bool {
	if len(f.fingerprints) > 0 {
		return fingerprint == f.fingerprints[id]
	}
	return id == f.selectedCred && fingerprint == f.fingerprint
}

func (f *contextRegionScopeFlow) setRegionRows(s *contextTableScreen, items []regionItem) {
	f.regions = dedupeRegionItems(items)
	f.rebuildRegionRows(s)
}

func (s *contextTableScreen) addResourceRegionItems(id config.CredentialID, items []regionItem) {
	s.regionFlow.addRegionItems(s, id, items)
}

func (f *contextRegionScopeFlow) addRegionItems(s *contextTableScreen, id config.CredentialID, items []regionItem) {
	for _, item := range items {
		name := strings.TrimSpace(item.name)
		if name == "" {
			continue
		}
		if !containsCredentialID(f.regionSources[name], id) {
			f.regionSources[name] = append(f.regionSources[name], id)
		}
	}
	regions := make([]regionItem, 0, len(f.regionSources))
	for name := range f.regionSources {
		regions = append(regions, regionItem{name: name})
	}
	f.setRegionRows(s, regions)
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

func (f *contextRegionScopeFlow) rebuildRegionRows(s *contextTableScreen) {
	rows := make([]table.Row, 0, len(f.regions))
	keys := make([]string, 0, len(f.regions))
	for _, item := range f.regions {
		key := strings.TrimSpace(item.name)
		mark := ""
		if f.regionTbl.Marked(key) {
			mark = "*"
		}
		rows = append(rows, table.Row{mark, item.name})
		keys = append(keys, key)
	}
	f.regionTbl.SetData(s.resRegionColumns(), rows, keys)
}

func (f *contextRegionScopeFlow) toggleCurrentRegionMark(s *contextTableScreen) {
	if f.regionTbl.ToggleMark(selectableResourceRegion) {
		f.rebuildRegionRows(s)
	}
}

func (f *contextRegionScopeFlow) markRegionRangeToCursor(s *contextTableScreen) {
	if f.regionTbl.MarkRange(selectableResourceRegion) {
		f.rebuildRegionRows(s)
	}
}

func (f *contextRegionScopeFlow) clearRegionMarks(s *contextTableScreen) {
	if f.regionTbl.ClearMarks() {
		f.rebuildRegionRows(s)
	}
}

func selectableResourceRegion(_ int, region string) bool {
	return strings.TrimSpace(region) != ""
}

func (f *contextRegionScopeFlow) selectedRegions() []string {
	return f.regionTbl.MarkedOrSelected(selectableResourceRegion)
}

func (f *contextRegionScopeFlow) submitSelectedRegions(s *contextTableScreen, m *model) tea.Cmd {
	regions := f.selectedRegions()
	if len(regions) == 0 {
		m.status = "⚠ mark or select region rows to create"
		return nil
	}
	return f.createRegionScopes(s, m, regions)
}

type regionScopeCreatePlan struct {
	credentialID config.CredentialID
	region       string
	alias        string
}

func (f *contextRegionScopeFlow) createRegionScopes(s *contextTableScreen, m *model, regions []string) tea.Cmd {
	plans := f.createPlans(m, regions)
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
		groupBase := f.credentialAlias
		if len(f.selectedCreds) > 1 {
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

func (f *contextRegionScopeFlow) createPlans(m *model, regions []string) []regionScopeCreatePlan {
	plans := make([]regionScopeCreatePlan, 0)
	for _, region := range regions {
		for _, credentialID := range f.regionSources[region] {
			if !containsCredentialID(f.selectedCreds, credentialID) {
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
	return s.regionFlow.view(s, m)
}

func (f *contextRegionScopeFlow) view(s *contextTableScreen, _ *model) string {
	if s.mode == contextTableModeResourceCredentialSelect {
		return lipgloss.JoinVertical(lipgloss.Left,
			accentStyle.Render("Choose Credential"),
			"",
			f.credentialTbl.View(),
		)
	}
	if s.mode == contextTableModeResourceRegionPicker {
		lines := []string{
			accentStyle.Render("Create Region Scopes"),
			dimStyle.Render("Credential: " + f.credentialAlias),
		}
		if f.load.Active() {
			lines = append(lines, dimStyle.Render("refreshing enabled regions..."))
		}
		if f.err != "" {
			lines = append(lines, errStyle.Render("⚠ could not refresh regions: "+f.err))
		}
		lines = append(lines, "", f.regionTbl.View())
		if len(f.regions) == 0 {
			lines = append(lines, dimStyle.Render("no enabled regions available"))
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	return dimStyle.Render("region scope creation cancelled")
}

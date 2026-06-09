package main

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/selection"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

func (s *contextTableScreen) openResourceCredentialSelect(m *model) tea.Cmd {
	if len(m.contextIssues) > 0 || m.contextRuntime == nil {
		m.status = "⚠ fix scope config before creating region scopes"
		return nil
	}
	s.mode = contextTableModeResourceCredentialSelect
	s.resCredentialIDs = make([]config.CredentialID, 0, len(m.cfg.Credentials))
	rows := make([]table.Row, 0, len(m.cfg.Credentials))
	for _, credential := range m.cfg.Credentials {
		if credential.Provider == config.CredentialProviderSSORegistration {
			continue
		}
		s.resCredentialIDs = append(s.resCredentialIDs, credential.ID)
		rows = append(rows, table.Row{
			firstNonEmpty(credential.Alias, string(credential.ID)),
			credentialContextParent(m, credential),
			string(credential.Provider),
			credentialContextDetails(m, credential),
		})
	}
	if len(s.resCredentialIDs) == 0 {
		m.status = "⚠ create an AWS-resolving credential before creating region scopes"
		return nil
	}
	s.resCredentialMarks = selection.New[config.CredentialID]()
	s.resSelectedCred = ""
	s.resSelectedCreds = nil
	s.resCredentialRows = rows
	s.resCredentialAlias = ""
	s.resFingerprint = ""
	s.resFingerprints = nil
	s.resRegionSources = nil
	s.resPending = 0
	s.resTotal = 0
	s.resRegions = nil
	s.resRegionMarks = selection.New[string]()
	s.resLoading = false
	s.resErr = ""
	s.rebuildResourceCredentialRows()
	s.tbl.SetCursor(0)
	m.status = ""
	return nil
}

func (s *contextTableScreen) rebuildResourceCredentialRows() {
	cursor := s.tbl.Cursor()
	rows := make([]table.Row, 0, len(s.resCredentialRows))
	for i, row := range s.resCredentialRows {
		mark := ""
		if i < len(s.resCredentialIDs) && s.resCredentialMarks.Marked(s.resCredentialIDs[i]) {
			mark = "*"
		}
		out := append(table.Row{mark}, row...)
		rows = append(rows, out)
	}
	tableview.ReplaceData(&s.tbl, s.resCredentialColumns(), rows)
	if len(rows) == 0 {
		return
	}
	if cursor < 0 || cursor >= len(rows) {
		cursor = 0
	}
	s.tbl.SetCursor(cursor)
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
	s.tbl, cmd = s.tbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) selectedResourceCredentialIDs() []config.CredentialID {
	selected := make([]config.CredentialID, 0, s.resCredentialMarks.Count())
	if s.resCredentialMarks.Count() > 0 {
		for _, id := range s.resCredentialIDs {
			if s.resCredentialMarks.Marked(id) {
				selected = append(selected, id)
			}
		}
		return selected
	}
	cursor := s.tbl.Cursor()
	if cursor >= 0 && cursor < len(s.resCredentialIDs) {
		selected = append(selected, s.resCredentialIDs[cursor])
	}
	return selected
}

func (s *contextTableScreen) toggleCurrentResourceCredentialMark() {
	if s.resCredentialMarks.Toggle(s.resCredentialIDs, s.tbl.Cursor(), selectableResourceCredential) {
		s.rebuildResourceCredentialRows()
	}
}

func (s *contextTableScreen) markResourceCredentialRangeToCursor() {
	if s.resCredentialMarks.MarkRange(s.resCredentialIDs, s.tbl.Cursor(), selectableResourceCredential) {
		s.rebuildResourceCredentialRows()
	}
}

func (s *contextTableScreen) clearResourceCredentialMarks() {
	if s.resCredentialMarks.Clear() {
		s.rebuildResourceCredentialRows()
	}
}

func selectableResourceCredential(_ int, id config.CredentialID) bool {
	return id != ""
}

func (s *contextTableScreen) openResourceRegionPicker(m *model, ids []config.CredentialID) tea.Cmd {
	s.mode = contextTableModeResourceRegionPicker
	s.resSelectedCred = ""
	if len(ids) == 1 {
		s.resSelectedCred = ids[0]
	}
	s.resSelectedCreds = append([]config.CredentialID(nil), ids...)
	s.resCredentialAlias = resourceCredentialSelectionLabel(m, ids)
	s.resFingerprints = make(map[config.CredentialID]string, len(ids))
	s.resFingerprint = ""
	s.resRegionMarks = selection.New[string]()
	s.resRegionSources = make(map[string][]config.CredentialID)
	s.resLoading = true
	s.resErr = ""
	s.resPending = 0
	s.resTotal = 0
	s.setResourceRegionRows(nil)
	cmds := make([]tea.Cmd, 0, len(ids)+1)
	for _, id := range ids {
		fingerprint := credentialContextFingerprint(m.cfg, id)
		s.resFingerprints[id] = fingerprint
		if len(ids) == 1 {
			s.resFingerprint = fingerprint
		}
		if cached, ok := m.scopeStore.GetCredentialRegions(string(id), fingerprint); ok {
			s.addResourceRegionItems(id, regionItemsFromCache(cached))
		}
		s.resPending++
		s.resTotal++
		cmds = append(cmds, loadCredentialRegionsCmd(id, fingerprint, m.contextRuntime.resolver, m.regionListerForCredential, m.scopeStore))
	}
	s.tbl.SetCursor(0)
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
		s.resErr = ""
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
		s.resErr = formatAWSError(msg.err)
		if len(s.resRegions) > 0 {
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
	s.tbl, cmd = s.tbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) finishResourceRegionLoad(m *model) {
	s.resPending--
	if s.resPending <= 0 {
		s.resPending = 0
		s.resLoading = false
		m.spinnerActive = false
	}
}

func (s *contextTableScreen) resourceRegionFingerprintMatches(id config.CredentialID, fingerprint string) bool {
	if len(s.resFingerprints) > 0 {
		return fingerprint == s.resFingerprints[id]
	}
	return id == s.resSelectedCred && fingerprint == s.resFingerprint
}

func (s *contextTableScreen) setResourceRegionRows(items []regionItem) {
	s.resRegions = dedupeRegionItems(items)
	s.rebuildResourceRegionRows()
	if len(s.resRegions) > 0 && (s.tbl.Cursor() < 0 || s.tbl.Cursor() >= len(s.resRegions)) {
		s.tbl.SetCursor(0)
	}
}

func (s *contextTableScreen) addResourceRegionItems(id config.CredentialID, items []regionItem) {
	for _, item := range items {
		name := strings.TrimSpace(item.name)
		if name == "" {
			continue
		}
		if !containsCredentialID(s.resRegionSources[name], id) {
			s.resRegionSources[name] = append(s.resRegionSources[name], id)
		}
	}
	regions := make([]regionItem, 0, len(s.resRegionSources))
	for name := range s.resRegionSources {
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
	cursor := s.tbl.Cursor()
	rows := make([]table.Row, 0, len(s.resRegions))
	for _, item := range s.resRegions {
		mark := ""
		if s.resRegionMarks.Marked(item.name) {
			mark = "*"
		}
		rows = append(rows, table.Row{mark, item.name})
	}
	tableview.ReplaceData(&s.tbl, s.resRegionColumns(), rows)
	if len(rows) == 0 {
		return
	}
	if cursor < 0 || cursor >= len(rows) {
		cursor = 0
	}
	s.tbl.SetCursor(cursor)
}

func (s *contextTableScreen) toggleCurrentResourceRegionMark() {
	if s.resRegionMarks.Toggle(s.resourceRegionKeys(), s.tbl.Cursor(), selectableResourceRegion) {
		s.rebuildResourceRegionRows()
	}
}

func (s *contextTableScreen) markResourceRegionRangeToCursor() {
	if s.resRegionMarks.MarkRange(s.resourceRegionKeys(), s.tbl.Cursor(), selectableResourceRegion) {
		s.rebuildResourceRegionRows()
	}
}

func (s *contextTableScreen) clearResourceRegionMarks() {
	if s.resRegionMarks.Clear() {
		s.rebuildResourceRegionRows()
	}
}

func (s *contextTableScreen) resourceRegionKeys() []string {
	keys := make([]string, len(s.resRegions))
	for i, item := range s.resRegions {
		keys[i] = item.name
	}
	return keys
}

func selectableResourceRegion(_ int, region string) bool {
	return strings.TrimSpace(region) != ""
}

func (s *contextTableScreen) selectedResourceRegions() []string {
	selected := make([]string, 0, s.resRegionMarks.Count())
	if s.resRegionMarks.Count() > 0 {
		for _, item := range s.resRegions {
			if s.resRegionMarks.Marked(item.name) {
				selected = append(selected, item.name)
			}
		}
		return selected
	}
	cursor := s.tbl.Cursor()
	if cursor >= 0 && cursor < len(s.resRegions) {
		selected = append(selected, s.resRegions[cursor].name)
	}
	return selected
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
		groupBase := s.resCredentialAlias
		if len(s.resSelectedCreds) > 1 {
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
		for _, credentialID := range s.resRegionSources[region] {
			if !containsCredentialID(s.resSelectedCreds, credentialID) {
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
			s.tbl.View(),
		)
	}
	if s.mode == contextTableModeResourceRegionPicker {
		lines := []string{
			accentStyle.Render("Create Region Scopes"),
			dimStyle.Render("Credential: " + s.resCredentialAlias),
		}
		if s.resLoading {
			lines = append(lines, dimStyle.Render("refreshing enabled regions..."))
		}
		if s.resErr != "" {
			lines = append(lines, errStyle.Render("⚠ could not refresh regions: "+s.resErr))
		}
		lines = append(lines, "", s.tbl.View())
		if len(s.resRegions) == 0 {
			lines = append(lines, dimStyle.Render("no enabled regions available"))
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	return dimStyle.Render("region scope creation cancelled")
}

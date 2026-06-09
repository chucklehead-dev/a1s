package main

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type a1sAccountRoleRow struct {
	registrationID    config.CredentialID
	registrationAlias string
	item              accountRoleItem
	alias             string
	exists            bool
}

func (r a1sAccountRoleRow) accountRoleKey() string {
	return accountRoleKey(r.registrationID, r.item.accountID, r.item.roleName)
}

func accountRoleKey(registrationID config.CredentialID, accountID, roleName string) string {
	return string(registrationID) + "\x00" + strings.TrimSpace(accountID) + "\x00" + strings.TrimSpace(roleName)
}

func (s *contextTableScreen) a1sAccountRoleColumns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	return contextColumns(w, []columnSpec{
		{Title: "", Width: 1},
		{Title: "Alias", Width: s.a1sAliasWidth()},
		{Title: "Registration", Width: 18},
		{Title: "Account", FlexMin: 20},
		{Title: "Account ID", Width: 14},
		{Title: "Role", Width: 24},
		{Title: "State", Width: 8},
	})
}

func (s *contextTableScreen) a1sAliasWidth() int {
	rows := make([]table.Row, 0, len(s.a1sRows))
	for _, row := range s.a1sRows {
		rows = append(rows, table.Row{row.alias})
	}
	return fitColumnWidth("Alias", rows, 0, 8, 32)
}

func (s *contextTableScreen) openA1SSSOAccountRolesForSelection(m *model) tea.Cmd {
	if len(m.contextIssues) > 0 {
		m.status = "⚠ fix scope config before creating credentials"
		return nil
	}
	ids := s.selectedSSORegistrationIDs(m)
	if len(ids) == 0 {
		m.status = "⚠ mark or select SSO registration credentials"
		return nil
	}
	return s.openA1SSSOAccountRolesForIDs(m, ids)
}

func (s *contextTableScreen) selectedSSORegistrationIDs(m *model) []config.CredentialID {
	ids := s.credentialMarks.Ordered(s.credentialIDs)
	if len(ids) > 0 {
		return ids
	}
	cursor := s.tbl.Cursor()
	if cursor < 0 || cursor >= len(m.cfg.Credentials) {
		return nil
	}
	credential := m.cfg.Credentials[cursor]
	if credential.Provider != config.CredentialProviderSSORegistration {
		return nil
	}
	return []config.CredentialID{credential.ID}
}

func (s *contextTableScreen) openA1SSSOAccountRoles(m *model, id config.CredentialID) tea.Cmd {
	return s.openA1SSSOAccountRolesForIDs(m, []config.CredentialID{id})
}

func (s *contextTableScreen) openA1SSSOAccountRolesForIDs(m *model, ids []config.CredentialID) tea.Cmd {
	s.mode = contextTableModeA1SSSOAccountRoles
	s.a1sSsoIDs = append([]config.CredentialID(nil), ids...)
	s.a1sSelectedSso = ""
	if len(ids) == 1 {
		s.a1sSelectedSso = ids[0]
	}
	s.a1sFingerprints = make(map[config.CredentialID]string, len(ids))
	s.a1sLoad.Reset()
	s.a1sAccountsKnown = 0
	s.a1sAccountsDone = 0
	s.a1sFreshStarted = make(map[config.CredentialID]bool, len(ids))
	s.a1sFreshPrior = make(map[string]a1sAccountRoleRow)
	s.a1sRows = nil
	s.a1sErr = ""
	if s.h < 1 {
		s.a1sTbl.SetSize(s.w, 1)
	} else {
		s.a1sTbl.SetSize(s.w, s.h)
	}
	s.a1sTbl.ClearMarks()
	s.a1sTbl.SetData(s.a1sAccountRoleColumns(), nil, nil)
	s.a1sTbl.SetCursor(0)
	cmds := []tea.Cmd{m.spinner.Tick}
	for _, id := range ids {
		credential, ok := m.contextIndex.Credentials[id]
		if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
			continue
		}
		client := newSSORegistrationClient(*credential.SSORegistration, m.creds.SSORegistrations[id])
		fingerprint := ssoRegistrationFingerprint(id, *credential.SSORegistration)
		s.a1sFingerprints[id] = fingerprint
		if cached, ok := m.scopeStore.GetAccountRoles(string(id), fingerprint); ok {
			s.addA1SSOAccountRoleRows(m, id, accountRoleItemsFromCache(cached))
		}
		s.a1sLoad.Begin(1)
		cmds = append(cmds, streamSsoAccountRolesCmd(id, fingerprint, client, m.accountLister(client), m.scopeStore))
	}
	if !s.a1sLoad.Active() {
		m.spinnerActive = false
		m.status = "⚠ no valid SSO registration credentials selected"
		return nil
	}
	m.status = ""
	m.spinnerActive = true
	return tea.Batch(cmds...)
}

func (s *contextTableScreen) updateA1SSSOAccountRoles(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case ssoAccountRolesStreamMsg:
		return s.updateA1SSOAccountRolesStream(m, msg)
	case ssoAccountRolesLoadedMsg:
		if msg.fingerprint != s.a1sFingerprints[msg.ssoRegistrationID] {
			return nil
		}
		s.a1sErr = ""
		m.persistSsoCreds(msg.ssoRegistrationID, msg.creds)
		s.beginFreshA1SSOAccountRoleRows(msg.ssoRegistrationID)
		s.mergeA1SSOAccountRoleRows(m, msg.ssoRegistrationID, msg.items, false)
		s.finishA1SSOAccountRoleLoad(m)
		return nil
	case ssoAccountRolesLoadErrMsg:
		if msg.fingerprint != s.a1sFingerprints[msg.ssoRegistrationID] {
			return nil
		}
		s.handleA1SSOAccountRoleLoadErr(m, msg.err)
		return nil
	case tea.KeyPressMsg:
		switch {
		case resourceMarkRangeKey(msg):
			s.markA1SSORangeToCursor()
			return nil
		case resourceClearMarksKey(msg):
			s.clearA1SSOMarks()
			return nil
		case resourceToggleMarkKey(msg):
			s.toggleCurrentA1SSOMark()
			return nil
		}
		switch msg.String() {
		case "R":
			return s.openA1SSOAliasPrompt(m)
		case "enter":
			return s.submitA1SSOAccountRoles(m)
		case "esc":
			s.mode = contextTableModeTable
			_ = s.open(m, contextTableCredentials)
			m.status = "A1S-SSO credential creation cancelled"
			return nil
		}
	}
	var cmd tea.Cmd
	cmd = s.a1sTbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) updateA1SSOAccountRolesStream(m *model, msg ssoAccountRolesStreamMsg) tea.Cmd {
	event := msg.event
	terminal := event.done || event.err != nil
	if event.fingerprint == s.a1sFingerprints[event.ssoRegistrationID] {
		s.a1sAccountsKnown += event.accountsDiscovered
		s.a1sAccountsDone += event.accountsCompleted
		switch {
		case event.err != nil:
			s.handleA1SSOAccountRoleLoadErr(m, event.err)
		case event.done:
			s.beginFreshA1SSOAccountRoleRows(event.ssoRegistrationID)
			m.persistSsoCreds(event.ssoRegistrationID, event.creds)
			s.finishA1SSOAccountRoleLoad(m)
		default:
			s.a1sErr = ""
			s.beginFreshA1SSOAccountRoleRows(event.ssoRegistrationID)
			s.mergeA1SSOAccountRoleRows(m, event.ssoRegistrationID, event.items, false)
		}
	}
	if !terminal {
		return waitForSsoAccountRolesStream(msg.events)
	}
	return nil
}

func (s *contextTableScreen) beginFreshA1SSOAccountRoleRows(registrationID config.CredentialID) {
	if s.a1sFreshStarted == nil {
		s.a1sFreshStarted = make(map[config.CredentialID]bool)
	}
	if s.a1sFreshStarted[registrationID] {
		return
	}
	s.a1sFreshStarted[registrationID] = true
	if s.a1sFreshPrior == nil {
		s.a1sFreshPrior = make(map[string]a1sAccountRoleRow)
	}
	for _, row := range s.a1sRows {
		if row.registrationID == registrationID {
			s.a1sFreshPrior[row.accountRoleKey()] = row
		}
	}
	s.removeA1SSOAccountRoleRows(registrationID)
	s.a1sTbl.ClearMarks()
	s.rebuildA1SSOAccountRoleRows()
}

func (s *contextTableScreen) removeA1SSOAccountRoleRows(registrationID config.CredentialID) {
	rows := s.a1sRows[:0]
	for _, row := range s.a1sRows {
		if row.registrationID == registrationID {
			continue
		}
		rows = append(rows, row)
	}
	s.a1sRows = rows
}

func (s *contextTableScreen) finishA1SSOAccountRoleLoad(m *model) {
	s.a1sLoad.Finish()
	m.spinnerActive = s.a1sLoad.Active()
}

func (s *contextTableScreen) handleA1SSOAccountRoleLoadErr(m *model, err error) {
	s.finishA1SSOAccountRoleLoad(m)
	if len(s.a1sRows) == 0 {
		s.a1sErr = formatAWSError(err)
	} else {
		s.a1sErr = ""
		m.status = "⚠ could not refresh account/role rows; using cached rows"
	}
}

func (s *contextTableScreen) openA1SSOAliasPrompt(m *model) tea.Cmd {
	idx, ok := s.selectedA1SSOAccountRoleIndex()
	if !ok {
		return nil
	}
	if s.a1sRows[idx].exists {
		m.status = "⚠ existing SSO role credentials cannot be renamed here"
		return nil
	}
	s.mode = contextTableModeA1SSOAliasPrompt
	s.a1sRenameIndex = idx
	s.forms.rename.SetValue(contextRenameAliasField, s.a1sRows[idx].alias)
	return s.forms.rename.Focus(contextRenameAliasField)
}

func (s *contextTableScreen) updateA1SSOAliasPrompt(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return s.submitA1SSOAliasRename(m)
		case "esc":
			s.mode = contextTableModeA1SSSOAccountRoles
			s.a1sRenameIndex = -1
			s.forms.rename.Blur()
			m.status = "SSO role alias rename cancelled"
			return nil
		}
	}
	return s.forms.rename.Update(msg)
}

func (s *contextTableScreen) submitA1SSOAliasRename(m *model) tea.Cmd {
	idx := s.a1sRenameIndex
	if idx < 0 || idx >= len(s.a1sRows) {
		return nil
	}
	alias := strings.TrimSpace(s.forms.rename.Value(contextRenameAliasField))
	if alias == "" {
		m.status = "⚠ alias is required"
		return nil
	}
	if conflict := credentialAliasConflict(m.cfg, alias, ""); conflict != "" {
		m.status = "⚠ credential alias already exists: " + conflict
		return nil
	}
	for i, row := range s.a1sRows {
		if i == idx {
			continue
		}
		if alias == strings.TrimSpace(row.alias) {
			m.status = "⚠ pending SSO role alias already exists: " + alias
			return nil
		}
	}
	s.a1sRows[idx].alias = alias
	s.mode = contextTableModeA1SSSOAccountRoles
	s.a1sRenameIndex = -1
	s.forms.rename.Blur()
	s.rebuildA1SSOAccountRoleRows()
	m.status = "renamed SSO role alias to " + alias
	return nil
}

func (s *contextTableScreen) setA1SSOAccountRoleRows(m *model, items []accountRoleItem) {
	s.a1sRows = nil
	s.addA1SSOAccountRoleRows(m, s.a1sSelectedSso, items)
}

func (s *contextTableScreen) addA1SSOAccountRoleRows(m *model, registrationID config.CredentialID, items []accountRoleItem) {
	s.mergeA1SSOAccountRoleRows(m, registrationID, items, false)
}

func (s *contextTableScreen) replaceA1SSOAccountRoleRows(m *model, registrationID config.CredentialID, items []accountRoleItem) {
	s.mergeA1SSOAccountRoleRows(m, registrationID, items, true)
}

func (s *contextTableScreen) mergeA1SSOAccountRoleRows(m *model, registrationID config.CredentialID, items []accountRoleItem, replace bool) {
	prior := make(map[string]a1sAccountRoleRow)
	for key, row := range s.a1sFreshPrior {
		prior[key] = row
	}
	if replace {
		rows := s.a1sRows[:0]
		for _, row := range s.a1sRows {
			if row.registrationID == registrationID {
				prior[row.accountRoleKey()] = row
				continue
			}
			rows = append(rows, row)
		}
		s.a1sRows = rows
	}

	used := usedCredentialAliases(m.cfg)
	for _, row := range s.a1sRows {
		if row.alias != "" {
			used[row.alias] = struct{}{}
		}
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		row := prior[accountRoleKey(registrationID, item.accountID, item.roleName)]
		row.registrationID = registrationID
		row.registrationAlias = credentialAlias(m, registrationID)
		row.item = item
		key := row.accountRoleKey()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if alias, ok := existingSSORoleCredentialAlias(m.cfg, registrationID, item.accountID, item.roleName); ok {
			row.alias = alias
			row.exists = true
		} else {
			row.exists = false
			if strings.TrimSpace(row.alias) == "" {
				row.alias = uniqueCredentialAlias(defaultSSORoleCredentialAlias(item), used)
			} else {
				used[row.alias] = struct{}{}
			}
		}
		if idx := s.a1sAccountRoleRowIndex(key); idx >= 0 {
			s.a1sRows[idx] = row
		} else {
			s.a1sRows = append(s.a1sRows, row)
		}
	}
	sortA1SSOAccountRoleRows(s.a1sRows)
	s.rebuildA1SSOAccountRoleRows()
}

func sortA1SSOAccountRoleRows(rows []a1sAccountRoleRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		left := rows[i]
		right := rows[j]
		if cmp := strings.Compare(left.registrationAlias, right.registrationAlias); cmp != 0 {
			return cmp < 0
		}
		if cmp := strings.Compare(firstNonEmpty(left.item.accountName, left.item.accountID), firstNonEmpty(right.item.accountName, right.item.accountID)); cmp != 0 {
			return cmp < 0
		}
		if cmp := strings.Compare(left.item.accountID, right.item.accountID); cmp != 0 {
			return cmp < 0
		}
		return strings.Compare(left.item.roleName, right.item.roleName) < 0
	})
}

func (s *contextTableScreen) a1sAccountRoleRowIndex(key string) int {
	for i, row := range s.a1sRows {
		if row.accountRoleKey() == key {
			return i
		}
	}
	return -1
}

func (s *contextTableScreen) rebuildA1SSOAccountRoleRows() {
	rows := make([]table.Row, 0, len(s.a1sRows))
	keys := make([]string, 0, len(s.a1sRows))
	for _, row := range s.a1sRows {
		key := row.accountRoleKey()
		mark := ""
		if s.a1sTbl.Marked(key) {
			mark = "*"
		}
		state := ""
		if row.exists {
			state = "exists"
		}
		rows = append(rows, table.Row{
			mark,
			row.alias,
			row.registrationAlias,
			firstNonEmpty(row.item.accountName, row.item.accountID),
			row.item.accountID,
			row.item.roleName,
			state,
		})
		keys = append(keys, key)
	}
	s.a1sTbl.SetData(s.a1sAccountRoleColumns(), rows, keys)
}

func (s *contextTableScreen) toggleCurrentA1SSOMark() {
	if s.a1sTbl.ToggleMark(s.selectableA1SSORow) {
		s.rebuildA1SSOAccountRoleRows()
	}
}

func (s *contextTableScreen) markA1SSORangeToCursor() {
	if s.a1sTbl.MarkRange(s.selectableA1SSORow) {
		s.rebuildA1SSOAccountRoleRows()
	}
}

func (s *contextTableScreen) clearA1SSOMarks() {
	if s.a1sTbl.ClearMarks() {
		s.rebuildA1SSOAccountRoleRows()
	}
}

func (s *contextTableScreen) a1sRowKeys() []string {
	keys := make([]string, len(s.a1sRows))
	for i, row := range s.a1sRows {
		keys[i] = row.accountRoleKey()
	}
	return keys
}

func (s *contextTableScreen) selectableA1SSORow(_ int, key string) bool {
	idx := s.a1sAccountRoleRowIndex(key)
	return idx >= 0 && !s.a1sRows[idx].exists
}

func (s *contextTableScreen) selectedA1SSOAccountRoleIndex() (int, bool) {
	key, ok := s.a1sTbl.SelectedKey()
	if !ok {
		return -1, false
	}
	idx := s.a1sAccountRoleRowIndex(key)
	return idx, idx >= 0
}

func (s *contextTableScreen) selectedA1SSOAccountRoleKeys() []string {
	marked := s.a1sTbl.OrderedMarked()
	if len(marked) > 0 {
		selected := make([]string, 0, len(marked))
		for _, key := range marked {
			if s.selectableA1SSORow(0, key) {
				selected = append(selected, key)
			}
		}
		return selected
	}
	key, ok := s.a1sTbl.SelectedKey()
	if !ok || !s.selectableA1SSORow(0, key) {
		return nil
	}
	return []string{key}
}

func (s *contextTableScreen) submitA1SSOAccountRoles(m *model) tea.Cmd {
	selected := s.selectedA1SSOAccountRoleKeys()
	if len(selected) == 0 {
		m.status = "⚠ mark account/role rows to create"
		return nil
	}
	oldLen := len(m.cfg.Credentials)
	for _, key := range selected {
		idx := s.a1sAccountRoleRowIndex(key)
		if idx < 0 {
			continue
		}
		row := s.a1sRows[idx]
		if row.exists {
			continue
		}
		m.cfg.Credentials = append(m.cfg.Credentials, config.Credential{
			ID:       newCredentialID(row.alias, m.cfg),
			Alias:    row.alias,
			Provider: config.CredentialProviderSSORole,
			SSORole: &config.SSORoleCredentialProvider{
				RegistrationCredentialID: row.registrationID,
				AccountID:                row.item.accountID,
				AccountName:              row.item.accountName,
				RoleName:                 row.item.roleName,
			},
		})
	}
	created := len(m.cfg.Credentials) - oldLen
	if created == 0 {
		m.status = "⚠ selected account/role rows already exist"
		return nil
	}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:oldLen]
		m.status = "⚠ could not create credentials: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	_ = s.open(m, contextTableCredentials)
	m.status = fmt.Sprintf("created %d SSO role credential(s)", created)
	return nil
}

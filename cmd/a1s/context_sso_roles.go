package main

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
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

type contextSSORoleFlow struct {
	ssoIDs        []config.CredentialID
	selectedSso   config.CredentialID
	fingerprints  map[config.CredentialID]string
	load          loadProgress
	accountsKnown int
	accountsDone  int
	freshStarted  map[config.CredentialID]bool
	freshPrior    map[string]a1sAccountRoleRow
	rows          []a1sAccountRoleRow
	tbl           tableview.Model[string]
	renameIndex   int
	err           string
}

func newContextSSORoleFlow() contextSSORoleFlow {
	return contextSSORoleFlow{
		tbl:         newAppTableView[string](),
		renameIndex: -1,
	}
}

func (f *contextSSORoleFlow) reset() {
	*f = newContextSSORoleFlow()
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
	rows := make([]table.Row, 0, len(s.ssoRoleFlow.rows))
	for _, row := range s.ssoRoleFlow.rows {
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
	return s.ssoRoleFlow.open(s, m, ids)
}

func (f *contextSSORoleFlow) open(s *contextTableScreen, m *model, ids []config.CredentialID) tea.Cmd {
	s.mode = contextTableModeA1SSSOAccountRoles
	f.ssoIDs = append([]config.CredentialID(nil), ids...)
	f.selectedSso = ""
	if len(ids) == 1 {
		f.selectedSso = ids[0]
	}
	f.fingerprints = make(map[config.CredentialID]string, len(ids))
	f.load.Reset()
	f.accountsKnown = 0
	f.accountsDone = 0
	f.freshStarted = make(map[config.CredentialID]bool, len(ids))
	f.freshPrior = make(map[string]a1sAccountRoleRow)
	f.rows = nil
	f.err = ""
	if s.h < 1 {
		f.tbl.SetSize(s.w, 1)
	} else {
		f.tbl.SetSize(s.w, s.h)
	}
	f.tbl.ClearMarks()
	f.tbl.SetData(s.a1sAccountRoleColumns(), nil, nil)
	f.tbl.SetCursor(0)
	cmds := []tea.Cmd{m.spinner.Tick}
	for _, id := range ids {
		credential, ok := m.contextIndex.Credentials[id]
		if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
			continue
		}
		client := newSSORegistrationClient(*credential.SSORegistration, m.creds.SSORegistrations[id])
		fingerprint := ssoRegistrationFingerprint(id, *credential.SSORegistration)
		f.fingerprints[id] = fingerprint
		if cached, ok := m.scopeStore.GetAccountRoles(string(id), fingerprint); ok {
			f.addRows(s, m, id, accountRoleItemsFromCache(cached))
		}
		f.load.Begin(1)
		cmds = append(cmds, streamSsoAccountRolesCmd(id, fingerprint, client, m.accountLister(client), m.scopeStore))
	}
	if !f.load.Active() {
		m.spinnerActive = false
		m.status = "⚠ no valid SSO registration credentials selected"
		return nil
	}
	m.status = ""
	m.spinnerActive = true
	return tea.Batch(cmds...)
}

func (s *contextTableScreen) updateA1SSSOAccountRoles(m *model, msg tea.Msg) tea.Cmd {
	return s.ssoRoleFlow.update(s, m, msg)
}

func (f *contextSSORoleFlow) update(s *contextTableScreen, m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case ssoAccountRolesStreamMsg:
		return f.updateStream(s, m, msg)
	case ssoAccountRolesLoadedMsg:
		if msg.fingerprint != f.fingerprints[msg.ssoRegistrationID] {
			return nil
		}
		f.err = ""
		m.persistSsoCreds(msg.ssoRegistrationID, msg.creds)
		f.beginFreshRows(s, msg.ssoRegistrationID)
		f.mergeRows(s, m, msg.ssoRegistrationID, msg.items, false)
		f.finishLoad(m)
		return nil
	case ssoAccountRolesLoadErrMsg:
		if msg.fingerprint != f.fingerprints[msg.ssoRegistrationID] {
			return nil
		}
		f.handleLoadErr(m, msg.err)
		return nil
	case tea.KeyPressMsg:
		switch {
		case resourceMarkRangeKey(msg):
			f.markRangeToCursor(s)
			return nil
		case resourceClearMarksKey(msg):
			f.clearMarks(s)
			return nil
		case resourceToggleMarkKey(msg):
			f.toggleCurrentMark(s)
			return nil
		}
		switch msg.String() {
		case "R":
			return f.openAliasPrompt(s, m)
		case "enter":
			return f.submit(s, m)
		case "esc":
			s.mode = contextTableModeTable
			_ = s.open(m, contextTableCredentials)
			m.status = "A1S-SSO credential creation cancelled"
			return nil
		}
	}
	var cmd tea.Cmd
	cmd = f.tbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) updateA1SSOAccountRolesStream(m *model, msg ssoAccountRolesStreamMsg) tea.Cmd {
	return s.ssoRoleFlow.updateStream(s, m, msg)
}

func (f *contextSSORoleFlow) updateStream(s *contextTableScreen, m *model, msg ssoAccountRolesStreamMsg) tea.Cmd {
	event := msg.event
	terminal := event.done || event.err != nil
	if event.fingerprint == f.fingerprints[event.ssoRegistrationID] {
		f.accountsKnown += event.accountsDiscovered
		f.accountsDone += event.accountsCompleted
		switch {
		case event.err != nil:
			f.handleLoadErr(m, event.err)
		case event.done:
			f.beginFreshRows(s, event.ssoRegistrationID)
			m.persistSsoCreds(event.ssoRegistrationID, event.creds)
			f.finishLoad(m)
		default:
			f.err = ""
			f.beginFreshRows(s, event.ssoRegistrationID)
			f.mergeRows(s, m, event.ssoRegistrationID, event.items, false)
		}
	}
	if !terminal {
		return waitForSsoAccountRolesStream(msg.events)
	}
	return nil
}

func (f *contextSSORoleFlow) beginFreshRows(s *contextTableScreen, registrationID config.CredentialID) {
	if f.freshStarted == nil {
		f.freshStarted = make(map[config.CredentialID]bool)
	}
	if f.freshStarted[registrationID] {
		return
	}
	f.freshStarted[registrationID] = true
	if f.freshPrior == nil {
		f.freshPrior = make(map[string]a1sAccountRoleRow)
	}
	for _, row := range f.rows {
		if row.registrationID == registrationID {
			f.freshPrior[row.accountRoleKey()] = row
		}
	}
	f.removeRows(registrationID)
	f.tbl.ClearMarks()
	f.rebuildRows(s)
}

func (f *contextSSORoleFlow) removeRows(registrationID config.CredentialID) {
	rows := f.rows[:0]
	for _, row := range f.rows {
		if row.registrationID == registrationID {
			continue
		}
		rows = append(rows, row)
	}
	f.rows = rows
}

func (f *contextSSORoleFlow) finishLoad(m *model) {
	f.load.Finish()
	m.spinnerActive = f.load.Active()
}

func (f *contextSSORoleFlow) handleLoadErr(m *model, err error) {
	f.finishLoad(m)
	if len(f.rows) == 0 {
		f.err = formatAWSError(err)
	} else {
		f.err = ""
		m.status = "⚠ could not refresh account/role rows; using cached rows"
	}
}

func (s *contextTableScreen) openA1SSOAliasPrompt(m *model) tea.Cmd {
	return s.ssoRoleFlow.openAliasPrompt(s, m)
}

func (f *contextSSORoleFlow) openAliasPrompt(s *contextTableScreen, m *model) tea.Cmd {
	idx, ok := f.selectedIndex()
	if !ok {
		return nil
	}
	if f.rows[idx].exists {
		m.status = "⚠ existing SSO role credentials cannot be renamed here"
		return nil
	}
	s.mode = contextTableModeA1SSOAliasPrompt
	f.renameIndex = idx
	s.forms.rename.SetValue(contextRenameAliasField, f.rows[idx].alias)
	return s.forms.rename.Focus(contextRenameAliasField)
}

func (s *contextTableScreen) ssoAliasPromptSpec() contextFormPrompt {
	return contextFormPrompt{
		form:         &s.forms.rename,
		title:        "Rename SSO Role Alias",
		footer:       "enter save | esc cancel",
		cancelStatus: "SSO role alias rename cancelled",
		// The alias prompt nests inside the account/role picker; esc returns
		// there, not to the table.
		cancelMode: contextTableModeA1SSSOAccountRoles,
		onCancel:   func() { s.ssoRoleFlow.renameIndex = -1 },
		fields:     []contextFormPromptField{{name: contextRenameAliasField, label: "Alias"}},
		submit:     func(m *model) tea.Cmd { return s.ssoRoleFlow.submitAliasRename(s, m) },
	}
}

func (s *contextTableScreen) updateA1SSOAliasPrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateFormPrompt(m, msg, s.ssoAliasPromptSpec())
}

func (f *contextSSORoleFlow) submitAliasRename(s *contextTableScreen, m *model) tea.Cmd {
	idx := f.renameIndex
	if idx < 0 || idx >= len(f.rows) {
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
	for i, row := range f.rows {
		if i == idx {
			continue
		}
		if alias == strings.TrimSpace(row.alias) {
			m.status = "⚠ pending SSO role alias already exists: " + alias
			return nil
		}
	}
	f.rows[idx].alias = alias
	s.mode = contextTableModeA1SSSOAccountRoles
	f.renameIndex = -1
	s.forms.rename.Blur()
	f.rebuildRows(s)
	m.status = "renamed SSO role alias to " + alias
	return nil
}

func (s *contextTableScreen) setA1SSOAccountRoleRows(m *model, items []accountRoleItem) {
	s.ssoRoleFlow.setRows(s, m, items)
}

func (f *contextSSORoleFlow) setRows(s *contextTableScreen, m *model, items []accountRoleItem) {
	f.rows = nil
	f.addRows(s, m, f.selectedSso, items)
}

func (s *contextTableScreen) addA1SSOAccountRoleRows(m *model, registrationID config.CredentialID, items []accountRoleItem) {
	s.ssoRoleFlow.addRows(s, m, registrationID, items)
}

func (f *contextSSORoleFlow) addRows(s *contextTableScreen, m *model, registrationID config.CredentialID, items []accountRoleItem) {
	f.mergeRows(s, m, registrationID, items, false)
}

func (s *contextTableScreen) replaceA1SSOAccountRoleRows(m *model, registrationID config.CredentialID, items []accountRoleItem) {
	s.ssoRoleFlow.replaceRows(s, m, registrationID, items)
}

func (f *contextSSORoleFlow) replaceRows(s *contextTableScreen, m *model, registrationID config.CredentialID, items []accountRoleItem) {
	f.mergeRows(s, m, registrationID, items, true)
}

func (f *contextSSORoleFlow) mergeRows(s *contextTableScreen, m *model, registrationID config.CredentialID, items []accountRoleItem, replace bool) {
	prior := make(map[string]a1sAccountRoleRow)
	for key, row := range f.freshPrior {
		prior[key] = row
	}
	if replace {
		rows := f.rows[:0]
		for _, row := range f.rows {
			if row.registrationID == registrationID {
				prior[row.accountRoleKey()] = row
				continue
			}
			rows = append(rows, row)
		}
		f.rows = rows
	}

	used := usedCredentialAliases(m.cfg)
	for _, row := range f.rows {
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
		if idx := f.rowIndex(key); idx >= 0 {
			f.rows[idx] = row
		} else {
			f.rows = append(f.rows, row)
		}
	}
	sortA1SSOAccountRoleRows(f.rows)
	f.rebuildRows(s)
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
	return s.ssoRoleFlow.rowIndex(key)
}

func (f *contextSSORoleFlow) rowIndex(key string) int {
	for i, row := range f.rows {
		if row.accountRoleKey() == key {
			return i
		}
	}
	return -1
}

func (s *contextTableScreen) rebuildA1SSOAccountRoleRows() {
	s.ssoRoleFlow.rebuildRows(s)
}

func (f *contextSSORoleFlow) rebuildRows(s *contextTableScreen) {
	rows := make([]table.Row, 0, len(f.rows))
	keys := make([]string, 0, len(f.rows))
	for _, row := range f.rows {
		key := row.accountRoleKey()
		mark := ""
		if f.tbl.Marked(key) {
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
	f.tbl.SetData(s.a1sAccountRoleColumns(), rows, keys)
}

func (f *contextSSORoleFlow) toggleCurrentMark(s *contextTableScreen) {
	if f.tbl.ToggleMark(f.selectableRow) {
		f.rebuildRows(s)
	}
}

func (f *contextSSORoleFlow) markRangeToCursor(s *contextTableScreen) {
	if f.tbl.MarkRange(f.selectableRow) {
		f.rebuildRows(s)
	}
}

func (f *contextSSORoleFlow) clearMarks(s *contextTableScreen) {
	if f.tbl.ClearMarks() {
		f.rebuildRows(s)
	}
}

func (f *contextSSORoleFlow) selectableRow(_ int, key string) bool {
	idx := f.rowIndex(key)
	return idx >= 0 && !f.rows[idx].exists
}

func (f *contextSSORoleFlow) selectedIndex() (int, bool) {
	key, ok := f.tbl.SelectedKey()
	if !ok {
		return -1, false
	}
	idx := f.rowIndex(key)
	return idx, idx >= 0
}

func (f *contextSSORoleFlow) selectedKeys() []string {
	return f.tbl.MarkedOrSelected(f.selectableRow)
}

func (f *contextSSORoleFlow) submit(s *contextTableScreen, m *model) tea.Cmd {
	selected := f.selectedKeys()
	if len(selected) == 0 {
		m.status = "⚠ mark account/role rows to create"
		return nil
	}
	oldLen := len(m.cfg.Credentials)
	for _, key := range selected {
		idx := f.rowIndex(key)
		if idx < 0 {
			continue
		}
		row := f.rows[idx]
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

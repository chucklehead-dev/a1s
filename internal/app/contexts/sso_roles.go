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

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// AccountRoleRow is one streamed account/role row in the SSO role picker.
type AccountRoleRow struct {
	RegistrationID    config.CredentialID
	RegistrationAlias string
	Item              AccountRoleItem
	Alias             string
	Exists            bool
}

// Key identifies the row for table marks (registration+account+role).
func (r AccountRoleRow) Key() string {
	return accountRoleKey(r.RegistrationID, r.Item.AccountID, r.Item.RoleName)
}

func accountRoleKey(registrationID config.CredentialID, accountID, roleName string) string {
	return string(registrationID) + "\x00" + strings.TrimSpace(accountID) + "\x00" + strings.TrimSpace(roleName)
}

type SSORoleFlow struct {
	SSOIDs        []config.CredentialID
	SelectedSSO   config.CredentialID
	Fingerprints  map[config.CredentialID]string
	Load          loadprogress.Tracker
	AccountsKnown int
	AccountsDone  int
	FreshStarted  map[config.CredentialID]bool
	FreshPrior    map[string]AccountRoleRow
	Rows          []AccountRoleRow
	Tbl           tableview.Model[string]
	RenameIndex   int
	Err           string
}

func newSSORoleFlow() SSORoleFlow {
	return SSORoleFlow{
		Tbl:         newAppTableView[string](),
		RenameIndex: -1,
	}
}

func (f *SSORoleFlow) reset() {
	*f = newSSORoleFlow()
}

func (s *TableScreen) a1sAccountRoleColumns() []table.Column {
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

func (s *TableScreen) a1sAliasWidth() int {
	rows := make([]table.Row, 0, len(s.SSORoleFlow.Rows))
	for _, row := range s.SSORoleFlow.Rows {
		rows = append(rows, table.Row{row.Alias})
	}
	return fitColumnWidth("Alias", rows, 0, 8, 32)
}

func (c *Component) openA1SSSOAccountRolesForSelection(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 {
		h.SetStatus("⚠ fix scope config before creating credentials")
		return nil
	}
	ids := c.selectedSSORegistrationIDs(h)
	if len(ids) == 0 {
		h.SetStatus("⚠ mark or select SSO registration credentials")
		return nil
	}
	return c.openA1SSSOAccountRolesForIDs(h, ids)
}

func (c *Component) selectedSSORegistrationIDs(h Host) []config.CredentialID {
	s := &c.Table
	_ = s
	ids := s.CredentialMarks.Ordered(s.CredentialIDs)
	if len(ids) > 0 {
		return ids
	}
	cursor := s.Tbl.Cursor()
	if cursor < 0 || cursor >= len(h.Config().Credentials) {
		return nil
	}
	credential := h.Config().Credentials[cursor]
	if credential.Provider != config.CredentialProviderSSORegistration {
		return nil
	}
	return []config.CredentialID{credential.ID}
}

func (c *Component) openA1SSSOAccountRolesForIDs(h Host, ids []config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	return s.SSORoleFlow.open(c, h, ids)
}

func (f *SSORoleFlow) open(c *Component, h Host, ids []config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	s.Mode = TableModeA1SSSOAccountRoles
	f.SSOIDs = append([]config.CredentialID(nil), ids...)
	f.SelectedSSO = ""
	if len(ids) == 1 {
		f.SelectedSSO = ids[0]
	}
	f.Fingerprints = make(map[config.CredentialID]string, len(ids))
	f.Load.Reset()
	f.AccountsKnown = 0
	f.AccountsDone = 0
	f.FreshStarted = make(map[config.CredentialID]bool, len(ids))
	f.FreshPrior = make(map[string]AccountRoleRow)
	f.Rows = nil
	f.Err = ""
	if s.h < 1 {
		f.Tbl.SetSize(s.w, 1)
	} else {
		f.Tbl.SetSize(s.w, s.h)
	}
	f.Tbl.ClearMarks()
	f.Tbl.SetData(s.a1sAccountRoleColumns(), nil, nil)
	f.Tbl.SetCursor(0)
	cmds := []tea.Cmd{}
	for _, id := range ids {
		credential, ok := c.Index.Credentials[id]
		if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
			continue
		}
		client := NewSSORegistrationClient(*credential.SSORegistration, c.Creds.SSORegistrations[id])
		fingerprint := SSORegistrationFingerprint(id, *credential.SSORegistration)
		f.Fingerprints[id] = fingerprint
		if cached, ok := c.Session.ScopeCache.GetAccountRoles(string(id), fingerprint); ok {
			f.AddRows(c, h, id, AccountRoleItemsFromCache(cached))
		}
		f.Load.Begin(1)
		cmds = append(cmds, StreamSsoAccountRolesCmd(id, fingerprint, client, c.accountLister(client), c.Session.ScopeCache))
	}
	if !f.Load.Active() {
		_ = h.SetBusy(false)
		h.SetStatus("⚠ no valid SSO registration credentials selected")
		return nil
	}
	h.SetStatus("")
	cmds = append(cmds, h.SetBusy(true))
	return tea.Batch(cmds...)
}

func (c *Component) updateA1SSSOAccountRoles(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return s.SSORoleFlow.update(c, h, msg)
}

func (f *SSORoleFlow) update(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch msg := msg.(type) {
	case SSOAccountRolesStreamMsg:
		return f.updateStream(c, h, msg)
	case SSOAccountRolesLoadedMsg:
		if msg.Fingerprint != f.Fingerprints[msg.SSORegistrationID] {
			return nil
		}
		f.Err = ""
		c.persistSsoCredsSeam(h, msg.SSORegistrationID, msg.Creds)
		f.beginFreshRows(s, msg.SSORegistrationID)
		f.mergeRows(c, h, msg.SSORegistrationID, msg.Items, false)
		f.finishLoad(c, h)
		return nil
	case SSOAccountRolesLoadErrMsg:
		if msg.Fingerprint != f.Fingerprints[msg.SSORegistrationID] {
			return nil
		}
		f.handleLoadErr(c, h, msg.Err)
		return nil
	case tea.KeyPressMsg:
		switch {
		case browse.MarkRangeKey(msg):
			f.markRangeToCursor(s)
			return nil
		case browse.ClearMarksKey(msg):
			f.clearMarks(s)
			return nil
		case browse.ToggleMarkKey(msg):
			f.toggleCurrentMark(s)
			return nil
		}
		switch msg.String() {
		case "R":
			return f.openAliasPrompt(c, h)
		case "enter":
			return f.submit(c, h)
		case "esc":
			s.Mode = TableModeTable
			_ = c.open(h, TableCredentials)
			h.SetStatus("A1S-SSO credential creation cancelled")
			return nil
		}
	}
	var cmd tea.Cmd
	cmd = f.Tbl.Update(msg)
	return cmd
}

// HandleSSOAccountRolesStream feeds one streamed account/role batch into the
// active picker (the app routes it only while InSSORolesMode).
func (c *Component) HandleSSOAccountRolesStream(h Host, msg SSOAccountRolesStreamMsg) tea.Cmd {
	s := &c.Table
	_ = s
	return s.SSORoleFlow.updateStream(c, h, msg)
}

func (f *SSORoleFlow) updateStream(c *Component, h Host, msg SSOAccountRolesStreamMsg) tea.Cmd {
	s := &c.Table
	_ = s
	event := msg.Event
	terminal := event.Done || event.Err != nil
	if event.Fingerprint == f.Fingerprints[event.SSORegistrationID] {
		f.AccountsKnown += event.AccountsDiscovered
		f.AccountsDone += event.AccountsCompleted
		switch {
		case event.Err != nil:
			f.handleLoadErr(c, h, event.Err)
		case event.Done:
			f.beginFreshRows(s, event.SSORegistrationID)
			c.persistSsoCredsSeam(h, event.SSORegistrationID, event.Creds)
			f.finishLoad(c, h)
		default:
			f.Err = ""
			f.beginFreshRows(s, event.SSORegistrationID)
			f.mergeRows(c, h, event.SSORegistrationID, event.Items, false)
		}
	}
	if !terminal {
		return WaitForSsoAccountRolesStream(msg.Events)
	}
	return nil
}

func (f *SSORoleFlow) beginFreshRows(s *TableScreen, registrationID config.CredentialID) {
	if f.FreshStarted == nil {
		f.FreshStarted = make(map[config.CredentialID]bool)
	}
	if f.FreshStarted[registrationID] {
		return
	}
	f.FreshStarted[registrationID] = true
	if f.FreshPrior == nil {
		f.FreshPrior = make(map[string]AccountRoleRow)
	}
	for _, row := range f.Rows {
		if row.RegistrationID == registrationID {
			f.FreshPrior[row.Key()] = row
		}
	}
	f.removeRows(registrationID)
	f.Tbl.ClearMarks()
	f.RebuildRows(s)
}

func (f *SSORoleFlow) removeRows(registrationID config.CredentialID) {
	rows := f.Rows[:0]
	for _, row := range f.Rows {
		if row.RegistrationID == registrationID {
			continue
		}
		rows = append(rows, row)
	}
	f.Rows = rows
}

func (f *SSORoleFlow) finishLoad(c *Component, h Host) {
	f.Load.Finish()
	_ = h.SetBusy(f.Load.Active())
}

func (f *SSORoleFlow) handleLoadErr(c *Component, h Host, err error) {
	f.finishLoad(c, h)
	if len(f.Rows) == 0 {
		f.Err = awserror.Format(err)
	} else {
		f.Err = ""
		h.SetStatus("⚠ could not refresh account/role rows; using cached rows")
	}
}

func (f *SSORoleFlow) openAliasPrompt(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	idx, ok := f.selectedIndex()
	if !ok {
		return nil
	}
	if f.Rows[idx].Exists {
		h.SetStatus("⚠ existing SSO role credentials cannot be renamed here")
		return nil
	}
	s.Mode = TableModeA1SSOAliasPrompt
	f.RenameIndex = idx
	s.Forms.Rename.SetValue(RenameAliasField, f.Rows[idx].Alias)
	return s.Forms.Rename.Focus(RenameAliasField)
}

func (c *Component) ssoAliasPromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.Rename,
		title:        "Rename SSO Role Alias",
		footer:       "enter save | esc cancel",
		cancelStatus: "SSO role alias rename cancelled",
		// The alias prompt nests inside the account/role picker; esc returns
		// there, not to the table.
		cancelMode: TableModeA1SSSOAccountRoles,
		onCancel:   func() { s.SSORoleFlow.RenameIndex = -1 },
		fields:     []formPromptField{{name: RenameAliasField, label: "Alias"}},
		submit:     func(h Host) tea.Cmd { return c.Table.SSORoleFlow.submitAliasRename(c, h) },
	}
}

func (c *Component) updateA1SSOAliasPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.ssoAliasPromptSpec())
}

func (f *SSORoleFlow) submitAliasRename(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	idx := f.RenameIndex
	if idx < 0 || idx >= len(f.Rows) {
		return nil
	}
	alias := strings.TrimSpace(s.Forms.Rename.Value(RenameAliasField))
	if alias == "" {
		h.SetStatus("⚠ alias is required")
		return nil
	}
	if conflict := CredentialAliasConflict((*h.Config()), alias, ""); conflict != "" {
		h.SetStatus("⚠ credential alias already exists: " + conflict)
		return nil
	}
	for i, row := range f.Rows {
		if i == idx {
			continue
		}
		if alias == strings.TrimSpace(row.Alias) {
			h.SetStatus("⚠ pending SSO role alias already exists: " + alias)
			return nil
		}
	}
	f.Rows[idx].Alias = alias
	s.Mode = TableModeA1SSSOAccountRoles
	f.RenameIndex = -1
	s.Forms.Rename.Blur()
	f.RebuildRows(s)
	h.SetStatus("renamed SSO role alias to " + alias)
	return nil
}

func (f *SSORoleFlow) setRows(c *Component, h Host, items []AccountRoleItem) {
	s := &c.Table
	_ = s
	f.Rows = nil
	f.AddRows(c, h, f.SelectedSSO, items)
}

// AddRows merges streamed account/role items into the picker (tests inject
// batches directly).
func (f *SSORoleFlow) AddRows(c *Component, h Host, registrationID config.CredentialID, items []AccountRoleItem) {
	s := &c.Table
	_ = s
	f.mergeRows(c, h, registrationID, items, false)
}

func (f *SSORoleFlow) replaceRows(c *Component, h Host, registrationID config.CredentialID, items []AccountRoleItem) {
	s := &c.Table
	_ = s
	f.mergeRows(c, h, registrationID, items, true)
}

func (f *SSORoleFlow) mergeRows(c *Component, h Host, registrationID config.CredentialID, items []AccountRoleItem, replace bool) {
	s := &c.Table
	_ = s
	prior := make(map[string]AccountRoleRow)
	for key, row := range f.FreshPrior {
		prior[key] = row
	}
	if replace {
		rows := f.Rows[:0]
		for _, row := range f.Rows {
			if row.RegistrationID == registrationID {
				prior[row.Key()] = row
				continue
			}
			rows = append(rows, row)
		}
		f.Rows = rows
	}

	used := UsedCredentialAliases((*h.Config()))
	for _, row := range f.Rows {
		if row.Alias != "" {
			used[row.Alias] = struct{}{}
		}
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		row := prior[accountRoleKey(registrationID, item.AccountID, item.RoleName)]
		row.RegistrationID = registrationID
		row.RegistrationAlias = credentialAlias(c, h, registrationID)
		row.Item = item
		key := row.Key()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if alias, ok := ExistingSSORoleCredentialAlias((*h.Config()), registrationID, item.AccountID, item.RoleName); ok {
			row.Alias = alias
			row.Exists = true
		} else {
			row.Exists = false
			if strings.TrimSpace(row.Alias) == "" {
				row.Alias = UniqueCredentialAlias(DefaultSSORoleCredentialAlias(item), used)
			} else {
				used[row.Alias] = struct{}{}
			}
		}
		if idx := f.rowIndex(key); idx >= 0 {
			f.Rows[idx] = row
		} else {
			f.Rows = append(f.Rows, row)
		}
	}
	sortA1SSOAccountRoleRows(f.Rows)
	f.RebuildRows(s)
}

func sortA1SSOAccountRoleRows(rows []AccountRoleRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		left := rows[i]
		right := rows[j]
		if cmp := strings.Compare(left.RegistrationAlias, right.RegistrationAlias); cmp != 0 {
			return cmp < 0
		}
		if cmp := strings.Compare(firstNonEmpty(left.Item.AccountName, left.Item.AccountID), firstNonEmpty(right.Item.AccountName, right.Item.AccountID)); cmp != 0 {
			return cmp < 0
		}
		if cmp := strings.Compare(left.Item.AccountID, right.Item.AccountID); cmp != 0 {
			return cmp < 0
		}
		return strings.Compare(left.Item.RoleName, right.Item.RoleName) < 0
	})
}

func (f *SSORoleFlow) rowIndex(key string) int {
	for i, row := range f.Rows {
		if row.Key() == key {
			return i
		}
	}
	return -1
}

// RebuildRows re-renders the picker's table rows (tests call it after
// injecting Rows directly).
func (f *SSORoleFlow) RebuildRows(s *TableScreen) {
	rows := make([]table.Row, 0, len(f.Rows))
	keys := make([]string, 0, len(f.Rows))
	for _, row := range f.Rows {
		key := row.Key()
		mark := ""
		if f.Tbl.Marked(key) {
			mark = "*"
		}
		state := ""
		if row.Exists {
			state = "exists"
		}
		rows = append(rows, table.Row{
			mark,
			row.Alias,
			row.RegistrationAlias,
			firstNonEmpty(row.Item.AccountName, row.Item.AccountID),
			row.Item.AccountID,
			row.Item.RoleName,
			state,
		})
		keys = append(keys, key)
	}
	f.Tbl.SetData(s.a1sAccountRoleColumns(), rows, keys)
}

func (f *SSORoleFlow) toggleCurrentMark(s *TableScreen) {
	if f.Tbl.ToggleMark(f.selectableRow) {
		f.RebuildRows(s)
	}
}

func (f *SSORoleFlow) markRangeToCursor(s *TableScreen) {
	if f.Tbl.MarkRange(f.selectableRow) {
		f.RebuildRows(s)
	}
}

func (f *SSORoleFlow) clearMarks(s *TableScreen) {
	if f.Tbl.ClearMarks() {
		f.RebuildRows(s)
	}
}

func (f *SSORoleFlow) selectableRow(_ int, key string) bool {
	idx := f.rowIndex(key)
	return idx >= 0 && !f.Rows[idx].Exists
}

func (f *SSORoleFlow) selectedIndex() (int, bool) {
	key, ok := f.Tbl.SelectedKey()
	if !ok {
		return -1, false
	}
	idx := f.rowIndex(key)
	return idx, idx >= 0
}

func (f *SSORoleFlow) selectedKeys() []string {
	return f.Tbl.MarkedOrSelected(f.selectableRow)
}

func (f *SSORoleFlow) submit(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	selected := f.selectedKeys()
	if len(selected) == 0 {
		h.SetStatus("⚠ mark account/role rows to create")
		return nil
	}
	// Build the new credentials against a scratch copy first so the no-op case
	// (everything already exists) keeps its early return, while ID generation
	// still dedupes against credentials created earlier in the same batch.
	scratch := (*h.Config())
	scratch.Credentials = append([]config.Credential(nil), h.Config().Credentials...)
	toCreate := make([]config.Credential, 0, len(selected))
	for _, key := range selected {
		idx := f.rowIndex(key)
		if idx < 0 {
			continue
		}
		row := f.Rows[idx]
		if row.Exists {
			continue
		}
		credential := config.Credential{
			ID:       NewCredentialID(row.Alias, scratch),
			Alias:    row.Alias,
			Provider: config.CredentialProviderSSORole,
			SSORole: &config.SSORoleCredentialProvider{
				RegistrationCredentialID: row.RegistrationID,
				AccountID:                row.Item.AccountID,
				AccountName:              row.Item.AccountName,
				RoleName:                 row.Item.RoleName,
			},
		}
		toCreate = append(toCreate, credential)
		scratch.Credentials = append(scratch.Credentials, credential)
	}
	if len(toCreate) == 0 {
		h.SetStatus("⚠ selected account/role rows already exist")
		return nil
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		cfg.Credentials = append(cfg.Credentials, toCreate...)
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create credentials: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	_ = c.open(h, TableCredentials)
	h.SetStatus(fmt.Sprintf("created %d SSO role credential(s)", len(toCreate)))
	return nil
}

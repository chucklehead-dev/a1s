package contexts

// This file owns the SSO role picker's flow state machine: entry from the
// credentials table, the streamed account/role load, key dispatch, and
// credential creation on submit. Row presentation/merging lives in
// sso_roles_rows.go; the nested alias prompt in sso_roles_rename.go.

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	loadprogress "github.com/chucklehead-dev/a1s/internal/app/progress"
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
	Filter        pickerFilter
}

func newSSORoleFlow() SSORoleFlow {
	return SSORoleFlow{
		Tbl:         newAppTableView[string](),
		RenameIndex: -1,
		Filter:      newPickerFilter(),
	}
}

func (f *SSORoleFlow) reset() {
	*f = newSSORoleFlow()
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
	f.Filter.Reset()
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
		c.PersistSsoCreds(h, msg.SSORegistrationID, msg.Creds)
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
		if f.Filter.Active() {
			return f.updateFilterEntry(c, h, s, msg)
		}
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
		case "/":
			f.Filter.Open()
			f.RebuildRows(s)
			return nil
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

// updateFilterEntry drives the SSO role picker's inline filter: each typed
// character narrows the table live; esc first clears a non-empty query
// (restoring all rows) and on a second esc closes the filter entry.
func (f *SSORoleFlow) updateFilterEntry(c *Component, h Host, s *TableScreen, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if f.Filter.input.Value() != "" {
			// First esc: clear the live query, keep entry open.
			f.Filter.input.SetValue("")
			f.Filter.query = ""
			f.RebuildRows(s)
			return nil
		}
		// Second esc (empty input): close filter entry entirely.
		f.Filter.Reset()
		f.RebuildRows(s)
		return nil
	case "enter":
		// Commit the filter: close prompt entry but keep the query active.
		f.Filter.Commit()
		f.RebuildRows(s)
		return nil
	}
	ev, cmd := f.Filter.input.Update(msg)
	_ = ev
	f.RebuildRows(s)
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
			c.PersistSsoCreds(h, event.SSORegistrationID, event.Creds)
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

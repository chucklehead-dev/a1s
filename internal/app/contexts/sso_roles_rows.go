package contexts

// This file owns the SSO role picker's row presentation: column layout, the
// streamed-row merge/sort, table rebuild, and mark/selection helpers. The
// flow state machine lives in sso_roles.go; the nested alias prompt in
// sso_roles_rename.go.

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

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
// injecting Rows directly). When the picker filter is active it projects only
// matching rows into the tableview; the full Rows slice stays intact so marks
// and the source-of-truth list are unaffected.
func (f *SSORoleFlow) RebuildRows(s *TableScreen) {
	allRows := make([]table.Row, 0, len(f.Rows))
	allKeys := make([]string, 0, len(f.Rows))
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
		allRows = append(allRows, table.Row{
			mark,
			row.Alias,
			row.RegistrationAlias,
			firstNonEmpty(row.Item.AccountName, row.Item.AccountID),
			row.Item.AccountID,
			row.Item.RoleName,
			state,
		})
		allKeys = append(allKeys, key)
	}
	rows, keys := allRows, allKeys
	if q := f.Filter.Query(); q != "" {
		spec := filterspec.Parse(q)
		// Match against data columns only (skip the leading mark column at [0]).
		rows, keys = tableview.Filter(allRows, allKeys, spec, func(r table.Row) []string {
			if len(r) <= 1 {
				return nil
			}
			return r[1:]
		})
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

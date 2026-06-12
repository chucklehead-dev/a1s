package contexts

// This file owns the SDK profile picker's row presentation: column layout,
// the discovered-item ingest (alias defaulting + exists detection), table
// rebuild, and mark/selection helpers. The flow state machine lives in
// sdk_profiles.go.

import (
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

func (s *TableScreen) sdkProfileColumns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	return contextColumns(w, []columnSpec{
		{Title: "", Width: 1},
		{Title: "Alias", Width: s.sdkProfileAliasWidth()},
		{Title: "Profile", FlexMin: 20},
		{Title: "Type", Width: 14},
		{Title: "Region", Width: 14},
		{Title: "State", Width: 8},
	})
}

func (s *TableScreen) sdkProfileAliasWidth() int {
	rows := make([]table.Row, 0, len(s.SDKProfileFlow.Rows))
	for _, row := range s.SDKProfileFlow.Rows {
		rows = append(rows, table.Row{row.Alias})
	}
	return fitColumnWidth("Alias", rows, 0, 8, 32)
}

// SetItems replaces the picker's rows from discovered profiles (tests inject
// items directly). The default alias is the profile name (slugged, made
// unique against every existing credential alias/ID); a profile that already
// backs an SDK credential keeps that credential's alias and is not
// re-creatable.
func (f *SDKProfileFlow) SetItems(c *Component, h Host, items []SDKProfileItem) {
	s := &c.Table
	_ = s
	used := UsedCredentialAliases((*h.Config()))
	seen := make(map[string]struct{}, len(items))
	rows := make([]SDKProfileRow, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Name) == "" {
			continue
		}
		if _, ok := seen[item.Name]; ok {
			continue
		}
		seen[item.Name] = struct{}{}
		row := SDKProfileRow{Item: item}
		if alias, ok := ExistingSDKProfileCredentialAlias((*h.Config()), item.Name); ok {
			row.Alias = alias
			row.Exists = true
		} else {
			row.Alias = UniqueCredentialAlias(DefaultSDKProfileCredentialAlias(item.Name), used)
		}
		rows = append(rows, row)
	}
	f.Rows = rows
	f.RebuildRows(s)
}

func (f *SDKProfileFlow) rowIndex(key string) int {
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
func (f *SDKProfileFlow) RebuildRows(s *TableScreen) {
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
			row.Item.Name,
			row.Item.Kind,
			row.Item.Region,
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
	f.Tbl.SetData(s.sdkProfileColumns(), rows, keys)
}

func (f *SDKProfileFlow) toggleCurrentMark(s *TableScreen) {
	if f.Tbl.ToggleMark(f.selectableRow) {
		f.RebuildRows(s)
	}
}

func (f *SDKProfileFlow) markRangeToCursor(s *TableScreen) {
	if f.Tbl.MarkRange(f.selectableRow) {
		f.RebuildRows(s)
	}
}

func (f *SDKProfileFlow) clearMarks(s *TableScreen) {
	if f.Tbl.ClearMarks() {
		f.RebuildRows(s)
	}
}

func (f *SDKProfileFlow) selectableRow(_ int, key string) bool {
	idx := f.rowIndex(key)
	return idx >= 0 && !f.Rows[idx].Exists
}

func (f *SDKProfileFlow) selectedKeys() []string {
	return f.Tbl.MarkedOrSelected(f.selectableRow)
}

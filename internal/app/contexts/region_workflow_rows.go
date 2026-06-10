package contexts

// This file owns the region-scope flow's row presentation: rebuilding the
// credential and region tables, merging streamed region rows, and the
// mark/selection helpers for both pickers. The flow state machine lives in
// region_workflow.go; scope creation in region_workflow_create.go.

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/config"
)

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

package main

// Stateful hegel tests for the resource browser. The machine drives the
// resource list and column picker through generated UI-ish actions while never
// running returned tea.Cmd values, so it stays hermetic but still catches
// synchronous Update/View panics and table-shape regressions.

import (
	"slices"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"

	"hegel.dev/go/hegel"
)

type resourceListMachine struct {
	m       *model
	nextID  int
	columns []string
}

var resourceListColumns = []string{
	"PolicyArn",
	"DefaultVersionId",
	"AttachmentCount",
	"IsAttachable",
}

func newResourceListMachine(t *testing.T) *resourceListMachine {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	fg := newFakeGetter()
	p := providers{
		types:     func(*awsSession) typeLister { return &fakeTypeLister{} },
		resources: func(*awsSession) resourceLister { return &fakeResourceLister{} },
		schema:    func(*awsSession) schemaDescriber { return &fakeSchemaDescriber{} },
		detail:    func(*awsSession) fetch.DetailGetter { return fg },
	}
	m := withSession(newModelWithProviders(st, config.Config{}, config.Creds{}, p))
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	mm := &m
	mm.aws.roleName = "ReadOnly"
	mm.aws.typeName = "AWS::IAM::ManagedPolicy"
	mm.gen = 1
	mm.fetch.Reset(mm.gen, fg, mm.browseScopeKey(), mm.aws.typeName)
	mm.state = screenResourceList
	mm.overlay = overlayNone
	mm.resourceList.cols = slices.Clone(resourceListColumns[:2])
	mm.resourceList.reset()
	mm.resourceList.loading = false
	mm.schemaCache[mm.schemaKey(mm.aws.typeName)] = slices.Clone(resourceListColumns)
	mm.propagateSize()
	return &resourceListMachine{m: mm, columns: slices.Clone(resourceListColumns)}
}

func (rm *resourceListMachine) currentPageMsg(n int) resourcesPageMsg {
	ids := make([]string, 0, n)
	raw := make([]string, 0, n)
	for range n {
		rm.nextID++
		id := "policy-" + strconv.Itoa(rm.nextID)
		ids = append(ids, id)
		raw = append(raw, resourceListRaw(id, rm.nextID))
	}
	scope := rm.m.browseScope()
	return resourcesPageMsg{
		gen:         rm.m.gen,
		typeName:    rm.m.aws.typeName,
		targetScope: scope,
		scope:       scope,
		scopeKey:    scope.cacheKey(),
		ids:         ids,
		props:       raw,
	}
}

func resourceListRaw(id string, n int) string {
	return `{"PolicyArn":"arn:aws:iam::aws:policy/` + id + `","DefaultVersionId":"v` + strconv.Itoa(n%9+1) + `","AttachmentCount":` + strconv.Itoa(n%5) + `,"IsAttachable":true}`
}

func (rm *resourceListMachine) step(msg tea.Msg) {
	next, _ := rm.m.Update(msg)
	m := next.(model)
	rm.m = &m
}

func (rm *resourceListMachine) RuleResize(tc hegel.TestCase) {
	w := hegel.Draw(tc, hegel.Integers(1, 140))
	h := hegel.Draw(tc, hegel.Integers(1, 50))
	rm.step(tea.WindowSizeMsg{Width: w, Height: h})
}

func (rm *resourceListMachine) RuleAppendCurrentPage(tc hegel.TestCase) {
	tc.Assume(rm.m.aws != nil)
	n := hegel.Draw(tc, hegel.Integers(0, 4))
	rm.step(rm.currentPageMsg(n))
}

func (rm *resourceListMachine) RuleDropStalePage(tc hegel.TestCase) {
	tc.Assume(rm.m.aws != nil)
	beforeIDs := slices.Clone(rm.m.resourceList.ids)
	beforeRows := len(rm.m.resourceList.rows)
	msg := rm.currentPageMsg(hegel.Draw(tc, hegel.Integers(1, 3)))
	msg.gen = rm.m.gen - 1
	rm.step(msg)
	if !slices.Equal(rm.m.resourceList.ids, beforeIDs) || len(rm.m.resourceList.rows) != beforeRows {
		tc.Errorf("stale page mutated list: ids %v -> %v rows %d -> %d", beforeIDs, rm.m.resourceList.ids, beforeRows, len(rm.m.resourceList.rows))
		tc.FailNow()
	}
}

func (rm *resourceListMachine) RuleMoveCursor(tc hegel.TestCase) {
	tc.Assume(rm.m.state == screenResourceList && rm.m.overlay == overlayNone)
	key := hegel.Draw(tc, hegel.SampledFrom([]tea.KeyPressMsg{
		keyName(tea.KeyUp),
		keyName(tea.KeyDown),
	}))
	rm.step(key)
}

func (rm *resourceListMachine) RuleRefreshList(tc hegel.TestCase) {
	tc.Assume(rm.m.aws != nil && rm.m.state == screenResourceList && rm.m.overlay == overlayNone)
	before := rm.m.gen
	rm.step(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if rm.m.gen != before+1 {
		tc.Errorf("refresh gen = %d, want %d", rm.m.gen, before+1)
		tc.FailNow()
	}
}

func (rm *resourceListMachine) RuleOpenDetailAndBack(tc hegel.TestCase) {
	tc.Assume(rm.m.state == screenResourceList && rm.m.overlay == overlayNone && len(rm.m.resourceList.ids) > 0)
	rm.step(keyName(tea.KeyEnter))
	if rm.m.state == screenResourceDetail {
		rm.step(keyName(tea.KeyEscape))
	}
}

func (rm *resourceListMachine) RuleOpenColumns(tc hegel.TestCase) {
	tc.Assume(rm.m.state == screenResourceList && rm.m.overlay == overlayNone)
	rm.step(keyPress('c', "c"))
}

func (rm *resourceListMachine) RuleColumnKey(tc hegel.TestCase) {
	tc.Assume(rm.m.overlay == overlayColumns)
	key := hegel.Draw(tc, hegel.SampledFrom([]tea.KeyPressMsg{
		keyName(tea.KeyUp),
		keyName(tea.KeyDown),
		keyPress(tea.KeySpace, " "),
		tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl},
		tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl},
		keyName(tea.KeyDelete),
		keyPress('J', "J"),
		keyPress('K', "K"),
	}))
	rm.step(key)
}

func (rm *resourceListMachine) RuleSaveColumns(tc hegel.TestCase) {
	tc.Assume(rm.m.overlay == overlayColumns)
	rm.step(keyName(tea.KeyEnter))
}

func (rm *resourceListMachine) RuleCancelColumns(tc hegel.TestCase) {
	tc.Assume(rm.m.overlay == overlayColumns)
	rm.step(keyName(tea.KeyEscape))
}

func (rm *resourceListMachine) RuleDetailResult(tc hegel.TestCase) {
	tc.Assume(rm.m.aws != nil && len(rm.m.resourceList.ids) > 0)
	id := hegel.Draw(tc, hegel.SampledFrom(rm.m.resourceList.ids))
	stale := hegel.Draw(tc, hegel.Booleans())
	gen := rm.m.gen
	if stale {
		gen--
	}
	rm.step(resourceDetailReadyMsg{
		gen:        gen,
		identifier: id,
		json:       resourceListRaw(id, 7),
	})
}

func (rm *resourceListMachine) InvariantRenderTotal(tc hegel.TestCase) {
	defer func() {
		if r := recover(); r != nil {
			tc.Errorf("View panicked: %v", r)
			tc.FailNow()
		}
	}()
	_ = rm.m.View().Content
}

func (rm *resourceListMachine) InvariantTableShape(tc hegel.TestCase) {
	s := &rm.m.resourceList
	if len(s.rows) != len(s.ids) {
		tc.Errorf("rows len = %d, ids len = %d", len(s.rows), len(s.ids))
		tc.FailNow()
	}
	wantCells := len(s.cols) + 1
	for i, row := range s.rows {
		if len(row) != wantCells {
			tc.Errorf("row %d cells = %d, want %d (cols=%v row=%v)", i, len(row), wantCells, s.cols, row)
			tc.FailNow()
		}
	}
	wantTableCells := len(s.columns())
	if gotCols := len(s.tbl.Columns()); gotCols != wantTableCells {
		tc.Errorf("table columns = %d, want visible %d (resource cols=%v)", gotCols, wantTableCells, s.cols)
		tc.FailNow()
	}
	for i, row := range s.tbl.Rows() {
		if len(row) != wantTableCells {
			tc.Errorf("visible row %d cells = %d, want %d (row=%v)", i, len(row), wantTableCells, row)
			tc.FailNow()
		}
	}
}

func (rm *resourceListMachine) InvariantSelectedIDValid(tc hegel.TestCase) {
	id := rm.m.resourceList.selectedID()
	if id == "" {
		return
	}
	if !slices.Contains(rm.m.resourceList.ids, id) {
		tc.Errorf("selectedID = %q not in ids %v", id, rm.m.resourceList.ids)
		tc.FailNow()
	}
}

func (rm *resourceListMachine) InvariantColumnPickerDisjoint(tc hegel.TestCase) {
	if rm.m.overlay != overlayColumns {
		return
	}
	selected := rm.m.columnPicker.selectedSet()
	seen := make(map[string]bool, len(rm.m.columnPicker.choices))
	for _, choice := range rm.m.columnPicker.choices {
		if seen[choice.name] {
			tc.Errorf("column picker contains duplicate row %q", choice.name)
			tc.FailNow()
		}
		seen[choice.name] = true
		if choice.required || choice.selected {
			continue
		}
		name := choice.name
		if selected[name] {
			tc.Errorf("column %q is both marked and available", name)
			tc.FailNow()
		}
	}
}

func TestResourceList_Stateful(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		hegel.RunStateful(ht, newResourceListMachine(ht.T))
	}, hegel.WithTestCases(25))
}

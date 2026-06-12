package main

// Stateful hegel tests for the resource browser. The machine drives the
// resource list and column picker through generated UI-ish actions while never
// running returned tea.Cmd values, so it stays hermetic but still catches
// synchronous Update/View panics and table-shape regressions.

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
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
	// memberIDs tracks ids delivered under memberRowScope in generation
	// memberGen, for InvariantMemberRowOrigins (stale generations are skipped:
	// a refresh resets the list and its RefIndex).
	memberIDs map[string]bool
	memberGen int
}

// memberRowScope is a member region scope distinct from the machine's browse
// scope ("east"). Pages delivered with it model the group fan-out shape where
// PageMsg.RowScope identifies the member scope that owns the returned rows.
var memberRowScope = browse.RegionScope("member-west")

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
	// Never closed: background prefetches block rather than racing the
	// machine's scheduled messages with empty-JSON Stores from their own
	// goroutines (see newTimingModel for the full rationale).
	fg.release = make(chan struct{})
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
	mm.browse.List.Cols = slices.Clone(resourceListColumns[:2])
	mm.browse.List.Reset()
	mm.browse.List.Loading = false
	mm.browse.Session.SchemaCols[mm.schemaKey(mm.aws.typeName)] = slices.Clone(resourceListColumns)
	mm.propagateSize()
	return &resourceListMachine{m: mm, columns: slices.Clone(resourceListColumns)}
}

func (rm *resourceListMachine) currentPageMsg(n int) browse.PageMsg {
	ids := make([]string, 0, n)
	raw := make([]string, 0, n)
	for range n {
		rm.nextID++
		id := "policy-" + strconv.Itoa(rm.nextID)
		ids = append(ids, id)
		raw = append(raw, resourceListRaw(id, rm.nextID))
	}
	return browse.PageMsg{
		Stamp:    rm.m.currentStamp(),
		RowScope: rm.m.browseScope(),
		IDs:      ids,
		Props:    raw,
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

// RuleAppendMemberScopePage delivers a page whose rows originate from a
// member scope other than the browse target (the group fan-out shape).
func (rm *resourceListMachine) RuleAppendMemberScopePage(tc hegel.TestCase) {
	tc.Assume(rm.m.aws != nil)
	if rm.memberGen != rm.m.gen {
		rm.memberIDs = nil // the list (and RefIndex) reset with the generation
		rm.memberGen = rm.m.gen
	}
	msg := rm.currentPageMsg(hegel.Draw(tc, hegel.Integers(1, 3)))
	msg.RowScope = memberRowScope
	rm.step(msg)
	if rm.memberIDs == nil {
		rm.memberIDs = make(map[string]bool)
	}
	for _, id := range msg.IDs {
		rm.memberIDs[id] = true
	}
}

func (rm *resourceListMachine) RuleDropStalePage(tc hegel.TestCase) {
	tc.Assume(rm.m.aws != nil)
	beforeIDs := slices.Clone(rm.m.browse.List.IDs)
	beforeRows := len(rm.m.browse.List.Rows)
	msg := rm.currentPageMsg(hegel.Draw(tc, hegel.Integers(1, 3)))
	msg.Stamp.Gen = rm.m.gen - 1
	rm.step(msg)
	if !slices.Equal(rm.m.browse.List.IDs, beforeIDs) || len(rm.m.browse.List.Rows) != beforeRows {
		tc.Errorf("stale page mutated list: ids %v -> %v rows %d -> %d", beforeIDs, rm.m.browse.List.IDs, beforeRows, len(rm.m.browse.List.Rows))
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
	tc.Assume(rm.m.state == screenResourceList && rm.m.overlay == overlayNone && len(rm.m.browse.List.IDs) > 0)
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
	tc.Assume(rm.m.aws != nil && len(rm.m.browse.List.IDs) > 0)
	id := hegel.Draw(tc, hegel.SampledFrom(rm.m.browse.List.IDs))
	stale := hegel.Draw(tc, hegel.Booleans())
	gen := rm.m.gen
	if stale {
		gen--
	}
	rm.step(browse.DetailReadyMsg{
		Stamp:      browseStamp{Gen: gen},
		Identifier: id,
		JSON:       resourceListRaw(id, 7),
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
	s := &rm.m.browse.List
	if len(s.Rows) != len(s.IDs) {
		tc.Errorf("rows len = %d, ids len = %d", len(s.Rows), len(s.IDs))
		tc.FailNow()
	}
	wantCells := len(s.Cols) + 1
	for i, row := range s.Rows {
		if len(row) != wantCells {
			tc.Errorf("row %d cells = %d, want %d (cols=%v row=%v)", i, len(row), wantCells, s.Cols, row)
			tc.FailNow()
		}
	}
	wantTableCells := len(s.VisibleColumns())
	if gotCols := len(s.Tbl.Columns()); gotCols != wantTableCells {
		tc.Errorf("table columns = %d, want visible %d (resource cols=%v)", gotCols, wantTableCells, s.Cols)
		tc.FailNow()
	}
	for i, row := range s.Tbl.Rows() {
		if len(row) != wantTableCells {
			tc.Errorf("visible row %d cells = %d, want %d (row=%v)", i, len(row), wantTableCells, row)
			tc.FailNow()
		}
	}
}

func (rm *resourceListMachine) InvariantSelectedIDValid(tc hegel.TestCase) {
	id := rm.m.browse.List.SelectedID()
	if id == "" {
		return
	}
	if !slices.Contains(rm.m.browse.List.IDs, id) {
		tc.Errorf("selectedID = %q not in ids %v", id, rm.m.browse.List.IDs)
		tc.FailNow()
	}
}

// InvariantMemberRowOrigins: ResourceIdentityIncludesOrigin (specs/a1s.allium)
// — a row's identity includes its origin scope. Every row delivered under
// memberRowScope must be indexed in RefIndex by Ref{member scope, id}, and no
// RefIndex entry may rebind such an id to a different scope (the browse-target
// scope in particular).
func (rm *resourceListMachine) InvariantMemberRowOrigins(tc hegel.TestCase) {
	if rm.memberGen != rm.m.gen || len(rm.memberIDs) == 0 {
		return
	}
	list := &rm.m.browse.List
	for id := range rm.memberIDs {
		idx, ok := list.RefIndex[browse.Ref{Scope: memberRowScope, Identifier: id}]
		if !ok {
			tc.Errorf("member row %q is not indexed under its origin scope", id)
			tc.FailNow()
		}
		if idx < 0 || idx >= len(list.IDs) || list.IDs[idx] != id {
			tc.Errorf("member row %q indexed at %d, ids=%v", id, idx, list.IDs)
			tc.FailNow()
		}
	}
	for ref := range list.RefIndex {
		if rm.memberIDs[ref.Identifier] && !ref.Scope.Matches(memberRowScope) {
			tc.Errorf("member row %q rebound to scope %+v", ref.Identifier, ref.Scope)
			tc.FailNow()
		}
	}
}

func (rm *resourceListMachine) InvariantColumnPickerDisjoint(tc hegel.TestCase) {
	if rm.m.overlay != overlayColumns {
		return
	}
	selected := rm.m.browse.Columns.SelectedSet()
	seen := make(map[string]bool, len(rm.m.browse.Columns.Choices))
	for _, choice := range rm.m.browse.Columns.Choices {
		if seen[choice.Name] {
			tc.Errorf("column picker contains duplicate row %q", choice.Name)
			tc.FailNow()
		}
		seen[choice.Name] = true
		if choice.Required || choice.Selected {
			continue
		}
		name := choice.Name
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

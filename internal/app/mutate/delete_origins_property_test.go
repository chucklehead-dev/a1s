package mutate

// Spec-propagated property (specs/a1s.allium): DeleteBatchUsesRowOrigins —
// every resource in a delete batch carries its own ORIGIN scope. For a group
// browse the list's rows come from different member region scopes; the delete
// targets resolved from marked rows (or the cursor row) must each carry that
// row's member scope, never an empty scope and never the group scope the
// browse is targeting. Exercises the real ScopeAt / MarkedRefs / SelectedRef
// mechanics: rows and keys installed through RebuildAllRows, marks toggled at
// the cursor.

import (
	"fmt"
	"testing"

	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestDeleteBatchTargetsCarryRowOriginsProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		c := New(Options{})
		h := newFakeHost()
		h.surface = BodyList
		h.snap.Scope = browse.GroupScope("g1") // browsing the GROUP scope

		// Distinct member region scopes; each row originates from one of them.
		memberCount := hegel.Draw(ht, hegel.Integers(1, 3))
		members := make([]browse.Scope, 0, memberCount)
		for i := 0; i < memberCount; i++ {
			members = append(members, browse.RegionScope(config.RegionScopeID(fmt.Sprintf("rs-%d", i))))
		}

		list := &h.browseComp.List
		list.SetSize(120, 30)
		list.Cols = []string{"Name"}
		rows := hegel.Draw(ht, hegel.Integers(1, 6))
		rowScopes := make([]browse.Scope, 0, rows)
		for i := 0; i < rows; i++ {
			scope := members[hegel.Draw(ht, hegel.Integers(0, memberCount-1))]
			rowScopes = append(rowScopes, scope)
			list.IDs = append(list.IDs, fmt.Sprintf("id-%d", i))
			list.Scopes = append(list.Scopes, scope)
			list.ListProps = append(list.ListProps, fmt.Sprintf(`{"Name":"n-%d"}`, i))
		}
		list.RebuildAllRows(h) // installs rows + per-row Ref keys in the table

		// Mark a random (possibly empty) subset at the cursor, the real path.
		wantMarked := make([]int, 0, rows)
		for i := 0; i < rows; i++ {
			if hegel.Draw(ht, hegel.Booleans()) {
				list.Tbl.SetCursor(i)
				list.ToggleCurrentMark(h)
				wantMarked = append(wantMarked, i)
			}
		}
		cursor := hegel.Draw(ht, hegel.Integers(0, rows-1))
		list.Tbl.SetCursor(cursor)

		targets := c.SelectedDeleteTargets(h)

		// With marks the targets are the marked rows in row order; without,
		// the single cursor row.
		wantRows := wantMarked
		if len(wantMarked) == 0 {
			wantRows = []int{cursor}
		}
		if len(targets) != len(wantRows) {
			ht.Fatalf("targets = %d, want %d (marked %v cursor %d)", len(targets), len(wantRows), wantMarked, cursor)
		}
		for i, target := range targets {
			row := wantRows[i]
			if target.Ref.Identifier != list.IDs[row] {
				ht.Errorf("target %d identifier = %q, want row %d (%q)", i, target.Ref.Identifier, row, list.IDs[row])
			}
			scope := target.Ref.Scope
			if scope.Empty() {
				ht.Errorf("target %d (%s) has an EMPTY scope", i, target.Ref.Identifier)
			}
			if scope.GroupID != "" {
				ht.Errorf("target %d (%s) carries the group scope %q, want its row origin", i, target.Ref.Identifier, scope.GroupID)
			}
			if !scope.Matches(rowScopes[row]) {
				ht.Errorf("target %d (%s) scope = %+v, want member scope %+v", i, target.Ref.Identifier, scope, rowScopes[row])
			}
		}
	}, hegel.WithTestCases(150))
}

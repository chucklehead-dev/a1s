package main

import (
	"reflect"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/tui/selection"
)

func TestMarkedOrCursorSelectionPrefersMarksInRowOrder(t *testing.T) {
	marks := selection.New[string]()
	marks.SetMarks(map[string]struct{}{
		"b": {},
		"d": {},
	})

	got := markedOrCursorSelection([]string{"a", "b", "c", "d"}, &marks, 0, nil)

	if want := []string{"b", "d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
}

func TestMarkedOrCursorSelectionFallsBackToCursor(t *testing.T) {
	marks := selection.New[string]()

	got := markedOrCursorSelection([]string{"a", "b", "c"}, &marks, 1, nil)

	if want := []string{"b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
}

func TestMarkedOrCursorSelectionFiltersUnselectableRows(t *testing.T) {
	marks := selection.New[int]()
	marks.SetMarks(map[int]struct{}{
		0: {},
		1: {},
	})
	selectable := func(_ int, key int) bool {
		return key%2 == 1
	}

	got := markedOrCursorSelection([]int{0, 1, 2}, &marks, 2, selectable)

	if want := []int{1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}

	empty := selection.New[int]()
	if got := markedOrCursorSelection([]int{0, 1, 2}, &empty, 2, selectable); got != nil {
		t.Fatalf("cursor fallback = %v, want nil for unselectable cursor", got)
	}
}

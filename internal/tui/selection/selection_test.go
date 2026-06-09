package selection

import "testing"

func TestToggleMarksAndUnmarksCurrentKey(t *testing.T) {
	s := New[string]()
	keys := []string{"a", "b"}

	if !s.Toggle(keys, 1, nil) {
		t.Fatal("toggle should mark row")
	}
	if !s.Marked("b") || s.Count() != 1 {
		t.Fatalf("marks = %#v count=%d, want b marked once", s.Marks(), s.Count())
	}
	if !s.Toggle(keys, 1, nil) {
		t.Fatal("toggle should unmark row")
	}
	if s.Marked("b") || s.Count() != 0 {
		t.Fatalf("marks = %#v count=%d, want empty", s.Marks(), s.Count())
	}
}

func TestToggleRejectsInvalidAndUnselectableRows(t *testing.T) {
	s := New[string]()
	keys := []string{"a", "b"}
	selectable := func(i int, key string) bool { return key != "b" }

	if s.Toggle(keys, -1, selectable) {
		t.Fatal("negative cursor should not change")
	}
	if s.Toggle(keys, 2, selectable) {
		t.Fatal("out-of-range cursor should not change")
	}
	if s.Toggle(keys, 1, selectable) {
		t.Fatal("unselectable row should not change")
	}
	if s.Count() != 0 {
		t.Fatalf("count = %d, want 0", s.Count())
	}
}

func TestMarkRangeFallsBackToToggleWhenEmpty(t *testing.T) {
	s := New[int]()
	keys := []int{10, 20, 30}

	if !s.MarkRange(keys, 2, nil) {
		t.Fatal("range with no anchor should toggle current row")
	}
	if !s.Marked(30) || s.Count() != 1 {
		t.Fatalf("marks = %#v count=%d, want only 30", s.Marks(), s.Count())
	}
}

func TestMarkRangeUsesNearestMarkedRow(t *testing.T) {
	s := New[int]()
	keys := []int{0, 1, 2, 3, 4}
	s.Toggle(keys, 0, nil)
	s.Toggle(keys, 4, nil)

	if !s.MarkRange(keys, 2, nil) {
		t.Fatal("range should add rows")
	}
	want := []int{0, 1, 2, 4}
	for _, key := range want {
		if !s.Marked(key) {
			t.Fatalf("missing mark %d in %#v", key, s.Marks())
		}
	}
	if s.Marked(3) {
		t.Fatalf("row 3 should not be marked when lower tie anchor wins: %#v", s.Marks())
	}
}

func TestMarkRangeSkipsUnselectableRows(t *testing.T) {
	s := New[int]()
	keys := []int{0, 1, 2, 3}
	selectable := func(i int, key int) bool { return key != 2 }
	s.Toggle(keys, 0, selectable)

	if !s.MarkRange(keys, 3, selectable) {
		t.Fatal("range should add selectable rows")
	}
	if !s.Marked(0) || !s.Marked(1) || !s.Marked(3) {
		t.Fatalf("expected 0,1,3 marked: %#v", s.Marks())
	}
	if s.Marked(2) {
		t.Fatalf("unselectable key was marked: %#v", s.Marks())
	}
}

func TestOrderedAndClear(t *testing.T) {
	s := New[string]()
	keys := []string{"a", "b", "c"}
	s.Toggle(keys, 2, nil)
	s.Toggle(keys, 0, nil)

	got := s.Ordered(keys)
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("ordered = %v, want [a c]", got)
	}
	if !s.Clear() {
		t.Fatal("clear should report change")
	}
	if s.Clear() {
		t.Fatal("clear on empty should report no change")
	}
}

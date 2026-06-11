package browse

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
)

func TestTagColumnSpelling(t *testing.T) {
	if !IsTagColumn("tag:Team") || IsTagColumn("tag:") || IsTagColumn("Tags") || IsTagColumn("Arn") {
		t.Fatal("IsTagColumn misclassifies")
	}
	if got := TagColumnKey("tag:Team"); got != "Team" {
		t.Fatalf("TagColumnKey = %q, want Team", got)
	}
	if got := TagColumnName("Team"); got != "tag:Team" {
		t.Fatalf("TagColumnName = %q, want tag:Team", got)
	}
	if got := plainPropertyColumns([]string{"Arn", "tag:Team", ColumnAccountID, "Tags"}); !reflect.DeepEqual(got, []string{"Arn", "Tags"}) {
		t.Fatalf("plainPropertyColumns = %v, want [Arn Tags]", got)
	}
}

// TestBuildRow_TagColumns: tag cells render from the row's Tags property in
// either CloudFormation shape, cached detail wins over the list row, and a
// missing tag stays a sparse empty cell.
func TestBuildRow_TagColumns(t *testing.T) {
	cols := []string{"tag:Team", "tag:Env"}

	listForm := `{"BucketName":"b1","Tags":[{"Key":"Team","Value":"core"},{"Key":"Env","Value":"prod"}]}`
	if got := buildRowWithOrigin("b1", listForm, cols, nil, Origin{}); !reflect.DeepEqual(got, table.Row{"b1", "core", "prod"}) {
		t.Fatalf("list-form row = %v, want [b1 core prod]", got)
	}

	mapForm := `{"BucketName":"b2","Tags":{"Team":"infra","Env":"dev"}}`
	if got := buildRowWithOrigin("b2", mapForm, cols, nil, Origin{}); !reflect.DeepEqual(got, table.Row{"b2", "infra", "dev"}) {
		t.Fatalf("map-form row = %v, want [b2 infra dev]", got)
	}

	// Sparse until detail lands: the list row has no Tags, the cached detail
	// does — the detail's tags render.
	sparse := `{"BucketName":"b3"}`
	detail := `{"BucketName":"b3","Tags":[{"Key":"Team","Value":"late"}]}`
	lookup := func(identifier string) (string, bool) { return detail, identifier == "b3" }
	if got := buildRowWithOrigin("b3", sparse, cols, lookup, Origin{}); !reflect.DeepEqual(got, table.Row{"b3", "late", ""}) {
		t.Fatalf("detail-tag row = %v, want [b3 late '']", got)
	}
	if got := buildRowWithOrigin("b3", sparse, cols, nil, Origin{}); !reflect.DeepEqual(got, table.Row{"b3", "", ""}) {
		t.Fatalf("sparse row = %v, want empty tag cells", got)
	}
}

// TestPrefetchNeeded_TagColumns: a selected tag column missing from the list
// row's tags forces detail prefetch; one already present in the row does not.
func TestPrefetchNeeded_TagColumns(t *testing.T) {
	withTags := `{"BucketName":"b","Arn":"a","Tags":[{"Key":"Team","Value":"core"}]}`
	if PrefetchNeeded(withTags, []string{"Arn", "tag:Team"}) {
		t.Fatal("tag present in the list row should not force prefetch")
	}
	if !PrefetchNeeded(withTags, []string{"Arn", "tag:Env"}) {
		t.Fatal("tag missing from the list row must force prefetch")
	}
	noTags := `{"BucketName":"b","Arn":"a"}`
	if !PrefetchNeeded(noTags, []string{"Arn", "tag:Team"}) {
		t.Fatal("row without Tags must force prefetch for a tag column")
	}
	// Metadata-only selections still skip prefetch.
	if PrefetchNeeded(noTags, []string{ColumnAccountID, ColumnRegion}) {
		t.Fatal("metadata-only selection should not force prefetch")
	}
}

// typeText drives the tag form one printable rune at a time, the way the
// terminal delivers text.
func typeText(s *ColumnPicker, h Host, text string) {
	for _, r := range text {
		s.Update(h, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// TestColumnPickerTagForm_AddsSelectedTagColumn: t opens the tag form, enter
// adds the tag:Key choice selected with the cursor parked on it, and the
// selection round-trips through SelectedNames (what enter-save persists).
func TestColumnPickerTagForm_AddsSelectedTagColumn(t *testing.T) {
	h := newSortFakeHost()
	s := NewColumnPicker()
	s.Open([]string{"Arn", "State"}, []string{"Arn"})

	s.Update(h, tea.KeyPressMsg{Code: 't', Text: "t"})
	if !s.TagEntry || !s.TextEntryFocused() {
		t.Fatal("t should open the focused tag form")
	}
	typeText(&s, h, "Team")
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	if s.TagEntry {
		t.Fatal("enter should close the tag form")
	}
	if got := s.SelectedNames(); !reflect.DeepEqual(got, []string{"Arn", "tag:Team"}) {
		t.Fatalf("SelectedNames = %v, want [Arn tag:Team]", got)
	}
	if got := s.Choices[s.Tbl.Cursor()].Name; got != "tag:Team" {
		t.Fatalf("cursor on %q, want the added tag:Team row", got)
	}

	// Re-adding the same key re-marks the existing choice, never duplicates.
	s.Update(h, tea.KeyPressMsg{Code: 't', Text: "t"})
	typeText(&s, h, "Team")
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEnter})
	count := 0
	for _, c := range s.Choices {
		if c.Name == "tag:Team" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("tag:Team choices = %d, want 1 (no duplicates)", count)
	}
}

// TestColumnPickerTagForm_EscAndEmptyCancel: esc and an empty key both close
// the form without touching the working copy; 't' typed into the form is
// text, not a reopen.
func TestColumnPickerTagForm_EscAndEmptyCancel(t *testing.T) {
	h := newSortFakeHost()
	s := NewColumnPicker()
	s.Open([]string{"Arn"}, []string{"Arn"})
	before := s.SelectedNames()

	s.Update(h, tea.KeyPressMsg{Code: 't', Text: "t"})
	typeText(&s, h, "tt") // 't' inside the form is text entry
	if got := s.TagForm.Value("key"); got != "tt" {
		t.Fatalf("form value = %q, want tt", got)
	}
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.TagEntry {
		t.Fatal("esc should close the tag form")
	}
	if got := s.SelectedNames(); !reflect.DeepEqual(got, before) {
		t.Fatalf("esc changed the working copy: %v -> %v", before, got)
	}

	s.Update(h, tea.KeyPressMsg{Code: 't', Text: "t"})
	typeText(&s, h, "   ")
	s.Update(h, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.TagEntry {
		t.Fatal("enter on a blank key should close the form")
	}
	if got := s.SelectedNames(); !reflect.DeepEqual(got, before) {
		t.Fatalf("blank key changed the working copy: %v -> %v", before, got)
	}
}

// TestSortByTagColumn: tag columns are sortable like any other cell, and the
// persisted form composes the direction after the tag key.
func TestSortByTagColumn(t *testing.T) {
	h := newSortFakeHost()
	s := NewListScreen()
	s.width = 80
	s.Cols = []string{"tag:Env"}
	for i, env := range []string{"prod", "dev", "staging"} {
		id := []string{"r0", "r1", "r2"}[i]
		s.IDs = append(s.IDs, id)
		s.Rows = append(s.Rows, table.Row{id, env})
	}
	s.CycleSort(h, 2)
	if got := s.visibleRows(s.Rows); got[0][1] != "dev" || got[2][1] != "staging" {
		t.Fatalf("tag sort rows = %v, want dev < prod < staging", got)
	}
	if want := []string{"tag:Env:asc"}; !reflect.DeepEqual(h.saved, want) {
		t.Fatalf("SaveSort = %v, want %v", h.saved, want)
	}
}

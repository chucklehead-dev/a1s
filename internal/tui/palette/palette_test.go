package palette

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

type item string

func (i item) Title() string       { return string(i) }
func (i item) Description() string { return "" }
func (i item) FilterValue() string { return string(i) }

func TestStartFilteringKeepsItemsAvailable(t *testing.T) {
	p := New(Options{Title: "Types", Filterable: true})
	if cmd := p.SetItems([]list.Item{item("bucket"), item("instance")}); cmd != nil {
		_ = cmd()
	}

	p.StartFiltering()

	if !p.SettingFilter() {
		t.Fatal("palette should be in filtering mode")
	}
	if got := p.FilterValue(); got != "" {
		t.Fatalf("filter = %q, want empty", got)
	}
	if got := len(p.Items()); got != 2 {
		t.Fatalf("items = %d, want 2", got)
	}
}

func TestUpdateDelegatesToList(t *testing.T) {
	p := New(Options{Title: "Types", Filterable: true})
	if cmd := p.SetItems([]list.Item{item("bucket")}); cmd != nil {
		_ = cmd()
	}

	if cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyDown}); cmd != nil {
		_ = cmd()
	}

	if got := p.SelectedItem().(item); got != "bucket" {
		t.Fatalf("selected item = %q, want bucket", got)
	}
}

func TestSelectMovesSelectedItem(t *testing.T) {
	p := New(Options{Title: "Actions"})
	if cmd := p.SetItems([]list.Item{item("view"), item("copy")}); cmd != nil {
		_ = cmd()
	}

	p.Select(1)

	if got := p.SelectedItem().(item); got != "copy" {
		t.Fatalf("selected item = %q, want copy", got)
	}
}

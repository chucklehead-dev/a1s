// Package palette is a compact filtered list for command/candidate pickers.
// It wraps bubbles/list with app-owned selection semantics: the component
// owns filtering and cursor state; callers interpret the selected item and
// produce app commands. Contract: docs/components/palette.md.
package palette

import (
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// Model is a reusable filtered list palette. It owns list interaction state but
// leaves selection semantics and side effects to callers.
type Model struct {
	list list.Model
}

// Options configure a palette instance.
type Options struct {
	Title           string
	ShowDescription bool
	Filterable      bool
	Styles          list.Styles
}

// New builds a compact list-backed palette.
func New(opts Options) Model {
	delegate := list.NewDefaultDelegate()
	delegate.ShowDescription = opts.ShowDescription
	delegate.SetSpacing(0)
	l := list.New(nil, delegate, 0, 0)
	l.Title = opts.Title
	if opts.Styles.Title.GetForeground() != nil {
		l.Styles = opts.Styles
	}
	l.SetShowHelp(false)
	l.SetFilteringEnabled(opts.Filterable)
	return Model{list: l}
}

// PreserveItemOrder keeps filtered results in input order instead of fuzzy-rank
// order.
func (m *Model) PreserveItemOrder() {
	m.list.Filter = list.UnsortedFilter
}

// StartFiltering opens the filter input with an empty query so all items remain
// visible while the user can type immediately.
func (m *Model) StartFiltering() {
	m.list.SetFilterText("")
	m.list.SetFilterState(list.Filtering)
}

func (m *Model) SetSize(w, h int) { m.list.SetSize(w, h) }
func (m *Model) SetItems(items []list.Item) tea.Cmd {
	return m.list.SetItems(items)
}
func (m *Model) Select(index int)          { m.list.Select(index) }
func (m *Model) Items() []list.Item        { return m.list.Items() }
func (m *Model) VisibleItems() []list.Item { return m.list.VisibleItems() }
func (m *Model) SelectedItem() list.Item   { return m.list.SelectedItem() }
func (m *Model) SettingFilter() bool       { return m.list.SettingFilter() }
func (m *Model) FilterState() list.FilterState {
	return m.list.FilterState()
}
func (m *Model) SetFilterState(state list.FilterState) {
	m.list.SetFilterState(state)
}
func (m *Model) FilterValue() string       { return m.list.FilterValue() }
func (m *Model) SetFilterText(text string) { m.list.SetFilterText(text) }
func (m *Model) View() string              { return m.list.View() }
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return cmd
}
func (m *Model) Wrapped() list.Model           { return m.list }
func (m *Model) SetWrapped(wrapped list.Model) { m.list = wrapped }

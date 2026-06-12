package contexts

// This file owns the shared filter-prompt machinery for the SSO role picker
// and the region-scope creation pickers (credential select and region picker).
// The grammar (substring / `re:` regex / `~` fuzzy / `!` inversion) comes from
// internal/tui/filterspec; the `/` prompt and focus rules are screen-owned here
// per the filterspec contract.
//
// UX: `/` opens the inline filter entry (one reserved line in the picker
// header). Each keystroke narrows the table live. `esc` first clears the query
// (if non-empty) restoring all rows; a second `esc` closes the filter entry
// and, if the picker is not the SSO alias prompt, returns to the parent mode.
// The filter resets whenever the picker is (re)opened. Marks survive filtering:
// they are stored against full-row keys and remain when the filter is cleared.

import (
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// pickerFilter is the shared inline-filter state carried by each flow that
// supports `/` filtering. The zero value is a closed, empty filter.
//
// State machine:
//   - Open: entry is visible, keys feed into input.
//   - Committed (active=false, query non-empty): entry closed but filter is
//     applied; a second '/' re-enters the entry with the committed query.
//   - Reset: entry closed, query empty (filter does nothing).
type pickerFilter struct {
	active bool
	query  string // the committed (or live-during-entry) filter text
	input  tuiprompt.Model
}

func newPickerFilter() pickerFilter {
	return pickerFilter{input: tuiprompt.New()}
}

// Active reports whether the filter prompt entry is open (keys feed into it).
func (f *pickerFilter) Active() bool { return f.active }

// Query is the current filter text (live from input when active, committed
// query otherwise; empty when no filter is in effect).
func (f *pickerFilter) Query() string {
	if f.active {
		return f.input.Value()
	}
	return f.query
}

// Open opens the filter entry seeded with the committed query.
func (f *pickerFilter) Open() {
	f.active = true
	f.input.SetValue(f.query)
}

// Commit closes the filter entry and persists the current input value as the
// committed query. Rows remain filtered by the committed query.
func (f *pickerFilter) Commit() {
	f.query = f.input.Value()
	f.active = false
}

// Reset closes the filter entry and clears both the input and the committed
// query (filter is deactivated entirely).
func (f *pickerFilter) Reset() {
	f.active = false
	f.query = ""
	f.input.SetValue("")
}

// promptLine renders the filter entry line: "filter/ <query>▌" when active,
// empty string when closed. Callers insert this between the title and the
// table body.
func (f *pickerFilter) promptLine() string {
	if !f.active {
		return ""
	}
	return "filter/ " + f.input.Value() + "▌"
}

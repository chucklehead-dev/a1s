package browse

import (
	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
)

// The `/` filter grammar (`!` exclude, `re:` regex, `~` fuzzy, default
// substring) is single-sourced in internal/tui/filterspec so non-browse tables
// share the same muscle memory. Browse keeps its own projection pipeline
// (filter + sort + marks + detail patching are interleaved in list_projection)
// and delegates only the pure parse+match.

// FilterError returns the committed filter's regex compile error text, or ""
// when the filter parses clean. While non-empty the filter is inert: every
// row stays visible until the pattern compiles.
func (s *ListScreen) FilterError() string {
	if err := filterspec.Parse(s.FilterQuery).Err(); err != nil {
		return err.Error()
	}
	return ""
}

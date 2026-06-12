// Package filterspec is the pure parse+match for the `/` filter grammar
// shared across a1s tables: substring (default), `re:` regex, `~` fuzzy
// subsequence, and a leading `!` row-level inversion. It carries no UI: the
// `/` prompt and focus rules stay screen-owned (prompt focus differs per
// surface), and row projection lives at the table seam (tableview.Visible).
//
// The grammar, single-sourced here:
//   - A leading `!` inverts the row match (applied at row level, see Match).
//   - `re:` selects a case-insensitive regex; an invalid pattern leaves the
//     spec INERT (Inert reports true, Err carries the compile error) so every
//     row stays visible until the pattern compiles.
//   - `~` selects fuzzy subsequence (pattern runes appear in order).
//   - anything else is a case-insensitive substring.
//
// All modes are case-insensitive in v1.
package filterspec

import (
	"regexp"
	"strings"
)

// Mode is the selected match mode after the optional `!` prefix is stripped.
type Mode int

const (
	// ModeSubstring is the default case-insensitive substring match.
	ModeSubstring Mode = iota
	// ModeRegex is a case-insensitive regex (the `re:` prefix).
	ModeRegex
	// ModeFuzzy is a case-insensitive subsequence match (the `~` prefix).
	ModeFuzzy
)

// Spec is one parsed filter query. The zero value (empty query) matches every
// cell; Invert flips the row decision; a non-nil Err makes the spec inert.
type Spec struct {
	Mode    Mode
	Invert  bool
	pattern string         // lowered pattern for substring/fuzzy
	re      *regexp.Regexp // compiled (?i) regex when Mode == ModeRegex
	err     error          // regex compile error; non-nil makes the spec inert
}

// Parse builds a Spec from a raw filter query. A leading `!` sets Invert; the
// remainder selects the mode. An invalid `re:` pattern returns a spec whose
// Err is set and whose Inert reports true.
func Parse(query string) Spec {
	spec := Spec{}
	rest := strings.TrimSpace(query)
	if strings.HasPrefix(rest, "!") {
		spec.Invert = true
		rest = rest[1:]
	}
	switch {
	case strings.HasPrefix(rest, "re:"):
		spec.Mode = ModeRegex
		pattern := rest[len("re:"):]
		re, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			spec.err = err
			return spec
		}
		spec.re = re
	case strings.HasPrefix(rest, "~"):
		spec.Mode = ModeFuzzy
		spec.pattern = strings.ToLower(rest[1:])
	default:
		spec.Mode = ModeSubstring
		spec.pattern = strings.ToLower(rest)
	}
	return spec
}

// Err returns the regex compile error, or nil when the query parses clean.
func (s Spec) Err() error { return s.err }

// Inert reports whether the spec is non-discriminating: a not-yet-valid regex
// (Err set) leaves every row visible until the pattern compiles. An empty
// substring/fuzzy pattern is NOT inert — combined with `!` it hides all rows,
// matching the resource list's `!` semantics.
func (s Spec) Inert() bool { return s.err != nil }

// MatchCell reports whether one rendered cell satisfies the spec's pattern
// (before inversion, which applies at row level — see Match).
func (s Spec) MatchCell(cell string) bool {
	switch s.Mode {
	case ModeRegex:
		return s.re != nil && s.re.MatchString(cell)
	case ModeFuzzy:
		return subsequenceMatch(strings.ToLower(cell), s.pattern)
	default:
		return strings.Contains(strings.ToLower(cell), s.pattern)
	}
}

// Match reports whether a row stays visible: any cell matching the pattern,
// XOR'd with the spec's `!` inversion — so Invert shows exactly the complement
// of the un-inverted match over the same cells.
func (s Spec) Match(cells []string) bool {
	matched := false
	for _, cell := range cells {
		if s.MatchCell(cell) {
			matched = true
			break
		}
	}
	return matched != s.Invert
}

// subsequenceMatch reports whether pattern's runes appear in s in order
// (not necessarily adjacent) — the simple fuzzy match behind `~`.
func subsequenceMatch(s, pattern string) bool {
	if pattern == "" {
		return true
	}
	want := []rune(pattern)
	i := 0
	for _, r := range s {
		if r != want[i] {
			continue
		}
		i++
		if i == len(want) {
			return true
		}
	}
	return false
}

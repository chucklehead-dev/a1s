package browse

import (
	"regexp"
	"strings"
)

// The filter grammar layered over the `/` overlay's query (parsed here, single
// site). A leading `!` inverts the row match; the remainder then selects the
// mode: `re:` for regex (chosen over a k9s-style leading `/` so the mode marker
// can't collide with the overlay's own open key), `~` for fuzzy subsequence,
// and anything else is the original case-insensitive substring. All modes are
// case-insensitive in v1. An invalid regex leaves the filter INERT (all rows
// shown) and carries the compile error for the caller's status line.
type filterMode int

const (
	filterSubstring filterMode = iota
	filterRegex
	filterFuzzy
)

type filterSpec struct {
	mode    filterMode
	invert  bool
	pattern string         // lowered pattern for substring/fuzzy
	re      *regexp.Regexp // compiled (?i) regex when mode == filterRegex
	err     error          // regex compile error; non-nil makes the spec inert
}

func parseFilterQuery(query string) filterSpec {
	spec := filterSpec{}
	rest := strings.TrimSpace(query)
	if strings.HasPrefix(rest, "!") {
		spec.invert = true
		rest = rest[1:]
	}
	switch {
	case strings.HasPrefix(rest, "re:"):
		spec.mode = filterRegex
		pattern := rest[len("re:"):]
		re, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			spec.err = err
			return spec
		}
		spec.re = re
	case strings.HasPrefix(rest, "~"):
		spec.mode = filterFuzzy
		spec.pattern = strings.ToLower(rest[1:])
	default:
		spec.mode = filterSubstring
		spec.pattern = strings.ToLower(rest)
	}
	return spec
}

// matchCell reports whether one rendered cell satisfies the spec's pattern
// (before inversion, which applies at row level — see rowMatchesFilter).
func (spec filterSpec) matchCell(cell string) bool {
	switch spec.mode {
	case filterRegex:
		return spec.re != nil && spec.re.MatchString(cell)
	case filterFuzzy:
		return subsequenceMatch(strings.ToLower(cell), spec.pattern)
	default:
		return strings.Contains(strings.ToLower(cell), spec.pattern)
	}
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

// FilterError returns the committed filter's regex compile error text, or ""
// when the filter parses clean. While non-empty the filter is inert: every
// row stays visible until the pattern compiles.
func (s *ListScreen) FilterError() string {
	if spec := parseFilterQuery(s.FilterQuery); spec.err != nil {
		return spec.err.Error()
	}
	return ""
}

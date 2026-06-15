package browse

import (
	"slices"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/prefetchstate"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// Session carries the browse cluster's construction-stable dependencies and
// session caches. The root model owns the fetcher's lifecycle; Session.Fetch
// is the same pointer. Styles is a value copy rewritten only through the
// root model's applyStyles funnel (live theme switches and per-scope
// accents — see docs/ARCHITECTURE.md Styles).
type Session struct {
	Fetch    *fetch.Fetcher
	FetchCfg fetch.Config
	// Prefetch is the persistent set of types needing detail prefetch;
	// nil = disabled (tests), which prefetches everything.
	Prefetch *prefetchstate.Store
	Keys     keys.Map
	Styles   theme.Styles

	// SchemaCols caches available column names per SchemaKeyFor(scope, type).
	SchemaCols map[string][]string
	// ListCache caches paged ListResources rows per ListKeyFor(scope, type).
	ListCache map[string]*ListCacheEntry
}

// ShouldPrefetchDetails reports whether the browser should run its background
// GetResource detail prefetch for typeName.
func (s *Session) ShouldPrefetchDetails(typeName string) bool {
	if s.Prefetch == nil {
		return true
	}
	return s.Prefetch.Needs(typeName)
}

// SchemaKeyFor identifies a (scope, type) pair for the session schema cache.
func SchemaKeyFor(scope Scope, typeName string) string {
	return scope.CacheKey() + "/" + typeName
}

// ListKeyFor identifies a (scope, type) pair for the session list-row cache.
// It includes the scope so a context switch never hits foreign cached rows.
func ListKeyFor(scope Scope, typeName string) string {
	return scope.CacheKey() + "/" + typeName
}

// ListCacheEntry is the session cache of one (scope, type) pair's paginated
// ListResources results, so switching resource type via the ':' palette and
// back doesn't re-page from scratch. It stores ONLY raw list data — the
// identifiers, the parallel per-row raw ListResources Properties JSON, and the
// pagination cursor. It deliberately does NOT store rendered table rows: rows
// are re-derived from the live fetch cache on restore, so a detail that was
// refreshed/refetched while away is reflected, not frozen.
type ListCacheEntry struct {
	IDs       []string
	Scopes    []Scope
	ListProps []string // parallel to IDs; raw ListResources Properties JSON per row
	NextToken *string  // nil once pagination is complete
}

// MetadataColumn names for the synthetic origin columns available in resource
// tables.
const (
	ColumnAccountID = "AccountID"
	ColumnRegion    = "Region"
)

// MetadataColumns are the synthetic origin columns, in display order.
var MetadataColumns = []string{ColumnAccountID, ColumnRegion}

func IsMetadataColumn(column string) bool {
	switch column {
	case ColumnAccountID, ColumnRegion:
		return true
	default:
		return false
	}
}

// WithMetadataColumns prepends the synthetic origin columns to cols (deduped).
func WithMetadataColumns(cols []string) []string {
	out := slices.Clone(MetadataColumns)
	for _, col := range cols {
		if !slices.Contains(out, col) {
			out = append(out, col)
		}
	}
	return out
}

// PropertyColumns filters cols down to real resource properties (the synthetic
// origin columns removed).
func PropertyColumns(cols []string) []string {
	out := make([]string, 0, len(cols))
	for _, col := range cols {
		if !IsMetadataColumn(col) {
			out = append(out, col)
		}
	}
	return out
}

// PrefetchNeeded reports whether a type — represented by a ListResources row
// raw and the selected columns cols — needs a GetResource detail prefetch to
// populate the list: true when ListResources returns only the identifier (a
// single top-level key), OR when a selected column isn't resolvable from the
// row (its value must come from GetResource). Tag columns resolve through
// the row's Tags property, so a selected tag whose key is absent from the
// row's tags forces prefetch too. When nothing is missing, the columns are
// already in the page, so no background prefetch is needed.
func PrefetchNeeded(raw string, cols []string) bool {
	propertyCols := PropertyColumns(cols)
	if len(cols) > 0 && len(propertyCols) == 0 {
		return false
	}
	if len(props.TopLevelKeys(raw)) <= 1 {
		return true
	}
	plainCols := plainPropertyColumns(cols)
	found := props.ParsePropsKeys(&raw, plainCols)
	for _, c := range plainCols {
		if _, ok := found[c]; !ok {
			return true
		}
	}
	var tags map[string]string
	tagsParsed := false
	for _, c := range propertyCols {
		if !IsTagColumn(c) {
			continue
		}
		if !tagsParsed {
			tags = props.TagValues(raw)
			tagsParsed = true
		}
		if _, ok := tags[TagColumnKey(c)]; !ok {
			return true
		}
	}
	return false
}

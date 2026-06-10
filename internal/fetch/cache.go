package fetch

// This file owns the detail cache and the observed-columns union derived from
// stored payloads.

import (
	"sort"

	"github.com/chucklehead-dev/a1s/internal/props"
)

// Cached returns the cached detail JSON for a resource, if present.
func (f *Fetcher) Cached(scope, typeName, id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.cache[detailKey{scope, typeName, id}]
	return v, ok
}

// Invalidate drops any cached detail and failed-marker for a resource so a
// subsequent EnqueueDetail actually refetches it. Used by single-resource
// refresh on the detail screen.
func (f *Fetcher) Invalidate(scope, typeName, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := detailKey{scope, typeName, id}
	delete(f.cache, key)
	delete(f.failed, key)
}

// Store records a fetched detail JSON and folds its top-level keys into the
// observed-columns set for the scope/type.
func (f *Fetcher) Store(scope, typeName, id, raw string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cache[detailKey{scope, typeName, id}] = raw
	if raw == "" {
		return
	}
	ok := observedKey{scope, typeName}
	seen := make(map[string]bool, len(f.observed[ok]))
	for _, k := range f.observed[ok] {
		seen[k] = true
	}
	changed := false
	for _, k := range props.TopLevelKeys(raw) {
		if !seen[k] {
			seen[k] = true
			f.observed[ok] = append(f.observed[ok], k)
			changed = true
		}
	}
	if changed {
		sort.Strings(f.observed[ok])
	}
}

// ObservedColumns returns the sorted union of top-level property names observed
// across cached details for the scope/type. Used as the column candidate list
// when the CloudFormation schema is unavailable.
func (f *Fetcher) ObservedColumns(scope, typeName string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	src := f.observed[observedKey{scope, typeName}]
	out := make([]string, len(src))
	copy(out, src)
	return out
}

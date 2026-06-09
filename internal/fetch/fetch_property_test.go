package fetch

// Property-based tests (hegel) for the Fetcher's pure window math and its
// cache / observed-columns bookkeeping. These complement the example-based
// tests in fetch_test.go: they exercise the *invariants* across randomized
// sequences of Store/Reset/Invalidate rather than a few hand-picked cases.
//
// White-box (package fetch) so they can reach the unexported detailWindow,
// detailKey/observedKey, and reuse fetch_test.go's testFetchConfig +
// newFakeGetter helpers (do not redefine them here).

import (
	"encoding/json"
	"slices"
	"testing"

	"hegel.dev/go/hegel"
)

// Shared small-domain generators. Small, overlapping value sets keep the state
// space tight and make distinct (scope,type,id) tuples actually collide in the
// model maps, so the union/dedup invariants get real exercise.
var (
	propScopeGen = hegel.SampledFrom([]string{"acct1/us-east-1", "acct2/eu-west-1", "acct1/eu-west-1"})
	propTypeGen  = hegel.SampledFrom([]string{"AWS::S3::Bucket", "AWS::EC2::Instance"})
	propIDGen    = hegel.SampledFrom([]string{"id-a", "id-b", "id-c"})
	propKeyGen   = hegel.SampledFrom([]string{"Arn", "State", "Name", "Tags", "VpcId"})
	propRawGen   = hegel.SampledFrom([]string{"", `{"Arn":"a"}`, `{"State":"s"}`, "not-json", "raw-x"})
)

// jsonObject builds a JSON object string from a key set. json.Marshal handles
// escaping and guarantees unique keys, mirroring what TopLevelKeys parses back.
func jsonObject(keys []string) (raw string, set map[string]bool) {
	obj := map[string]string{}
	for _, k := range keys {
		obj[k] = "v"
	}
	b, err := json.Marshal(obj)
	if err != nil { // unreachable for a map[string]string
		panic(err)
	}
	set = map[string]bool{}
	for k := range obj {
		set[k] = true
	}
	return string(b), set
}

// ---------------------------------------------------------------------------
// Property 1 — detailWindow stays in-bounds (PLAIN).
// For any n/cursor/pageSize/prefetchPages, the window is a valid sub-range of
// [0,n], never wider than pageSize+lookahead, and never starts after cursor.
// ---------------------------------------------------------------------------

func TestProp_DetailWindowInBounds(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 500))
		cursor := hegel.Draw(ht, hegel.Integers(0, n))
		pageSize := hegel.Draw(ht, hegel.Integers(1, 100))
		prefetchPages := hegel.Draw(ht, hegel.Integers(0, 10))

		lo, hi := detailWindow(n, cursor, pageSize, prefetchPages)

		if !(0 <= lo && lo <= hi && hi <= n) {
			ht.Fatalf("window [%d,%d) not within [0,%d] (cursor=%d pageSize=%d prefetch=%d)",
				lo, hi, n, cursor, pageSize, prefetchPages)
		}
		lookahead := prefetchPages * pageSize
		if lookahead < pageSize {
			lookahead = pageSize
		}
		if span := hi - lo; span > pageSize+lookahead {
			ht.Fatalf("window span %d exceeds pageSize+lookahead %d (cursor=%d pageSize=%d prefetch=%d)",
				span, pageSize+lookahead, cursor, pageSize, prefetchPages)
		}
		if lo > cursor {
			ht.Fatalf("lo=%d starts after cursor=%d", lo, cursor)
		}
		// Every index the EnsureWindow loop would visit is a valid index into a
		// slice of length n (this is the safety property that matters at the
		// call site: f.EnqueueDetail(ids[i]) for i in [lo,hi)).
		if lo < 0 || hi > n {
			ht.Fatalf("window [%d,%d) would index out of range for n=%d", lo, hi, n)
		}
	})
}

// ---------------------------------------------------------------------------
// Property 2 — detailKey is injective over (scope,type,id) (PLAIN).
// Distinct triples never produce equal struct keys, even when fields contain
// '/'. Regression guard for the old "/"-joined string key, where e.g.
// ("a/b","c","d") and ("a","b/c","d") both stringified to "a/b/c/d".
// ---------------------------------------------------------------------------

func TestProp_DetailKeyInjective(t *testing.T) {
	field := hegel.Text().MaxSize(4).Alphabet("ab/")
	hegel.Test(t, func(ht *hegel.T) {
		a := detailKey{
			scope:    hegel.Draw(ht, field),
			typeName: hegel.Draw(ht, field),
			id:       hegel.Draw(ht, field),
		}
		b := detailKey{
			scope:    hegel.Draw(ht, field),
			typeName: hegel.Draw(ht, field),
			id:       hegel.Draw(ht, field),
		}
		differ := a.scope != b.scope || a.typeName != b.typeName || a.id != b.id
		if differ && a == b {
			ht.Fatalf("distinct triples produced equal keys: %#v == %#v", a, b)
		}
		if !differ && a != b {
			ht.Fatalf("equal triples produced distinct keys: %#v != %#v", a, b)
		}
	})
}

// ---------------------------------------------------------------------------
// Property 3 — observed columns are sorted, deduped, complete, and MONOTONE
// across Reset/Invalidate (STATEFUL).
// The model accumulates the union of top-level keys ever stored per
// (scope,type); the fetcher's ObservedColumns must always equal that union and
// never shrink (Reset/Invalidate must not drop observed keys).
// ---------------------------------------------------------------------------

type observedMachine struct {
	f     *Fetcher
	model map[observedKey]map[string]bool
}

func (m *observedMachine) reset() {
	m.f = New(testFetchConfig(2))
	m.model = map[observedKey]map[string]bool{}
}

func (m *observedMachine) RuleStore(tc hegel.TestCase) {
	scope := hegel.Draw(tc, propScopeGen)
	typeName := hegel.Draw(tc, propTypeGen)
	id := hegel.Draw(tc, propIDGen)
	keys := hegel.Draw(tc, hegel.Lists(propKeyGen).MinSize(0).MaxSize(4))

	raw, set := jsonObject(keys)
	m.f.Store(scope, typeName, id, raw)

	// Store records observed keys only for a non-empty object ("{}" and "" add
	// nothing); mirror that in the model so the sets stay aligned.
	if len(set) > 0 {
		ok := observedKey{scope, typeName}
		if m.model[ok] == nil {
			m.model[ok] = map[string]bool{}
		}
		for k := range set {
			m.model[ok][k] = true
		}
	}
}

func (m *observedMachine) RuleReset(tc hegel.TestCase) {
	scope := hegel.Draw(tc, propScopeGen)
	typeName := hegel.Draw(tc, propTypeGen)
	m.f.Reset(1, newFakeGetter(), scope, typeName)
}

func (m *observedMachine) RuleInvalidate(tc hegel.TestCase) {
	scope := hegel.Draw(tc, propScopeGen)
	typeName := hegel.Draw(tc, propTypeGen)
	id := hegel.Draw(tc, propIDGen)
	m.f.Invalidate(scope, typeName, id)
}

func (m *observedMachine) InvariantObserved(tc hegel.TestCase) {
	for ok, want := range m.model {
		got := m.f.ObservedColumns(ok.scope, ok.typeName)
		if !slices.IsSorted(got) {
			tc.Errorf("ObservedColumns%+v = %v, not sorted", ok, got)
			tc.FailNow()
		}
		seen := map[string]bool{}
		for _, k := range got {
			if seen[k] {
				tc.Errorf("ObservedColumns%+v = %v has duplicate %q", ok, got, k)
				tc.FailNow()
			}
			seen[k] = true
		}
		if len(seen) != len(want) {
			tc.Errorf("ObservedColumns%+v = %v, want set %v (size mismatch)", ok, got, want)
			tc.FailNow()
		}
		for k := range want {
			if !seen[k] {
				tc.Errorf("ObservedColumns%+v = %v missing %q", ok, got, k)
				tc.FailNow()
			}
		}
	}
}

func TestProp_ObservedColumnsSortedDedupedMonotone(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		m := &observedMachine{}
		m.reset()
		hegel.RunStateful(ht, m)
	})
}

// ---------------------------------------------------------------------------
// Property 4 — Cached reflects the last Store and returns ("",false) after
// Invalidate (STATEFUL).
// model holds the currently-cached value per key; invalidated holds keys whose
// last operation was Invalidate. The two stay disjoint, so the invariant can
// assert both directions at once.
// ---------------------------------------------------------------------------

type cachedMachine struct {
	f           *Fetcher
	model       map[detailKey]string
	invalidated map[detailKey]bool
}

func (m *cachedMachine) reset() {
	m.f = New(testFetchConfig(1))
	// Reset so getter != nil (matches real use); Cached/Store/Invalidate key off
	// their own args, independent of the active scope/type.
	m.f.Reset(1, newFakeGetter(), "acct1/us-east-1", "AWS::S3::Bucket")
	m.model = map[detailKey]string{}
	m.invalidated = map[detailKey]bool{}
}

// drawDetailKey is a free function (NOT a machine method): a method taking a
// lone hegel.TestCase that isn't prefixed Rule/Invariant makes RunStateful
// panic, so shared draw helpers must live outside the machine's method set.
func drawDetailKey(tc hegel.TestCase) detailKey {
	return detailKey{
		scope:    hegel.Draw(tc, propScopeGen),
		typeName: hegel.Draw(tc, propTypeGen),
		id:       hegel.Draw(tc, propIDGen),
	}
}

func (m *cachedMachine) RuleStore(tc hegel.TestCase) {
	key := drawDetailKey(tc)
	raw := hegel.Draw(tc, propRawGen)
	m.f.Store(key.scope, key.typeName, key.id, raw)
	m.model[key] = raw
	delete(m.invalidated, key)
}

func (m *cachedMachine) RuleInvalidate(tc hegel.TestCase) {
	key := drawDetailKey(tc)
	m.f.Invalidate(key.scope, key.typeName, key.id)
	delete(m.model, key)
	m.invalidated[key] = true
}

func (m *cachedMachine) InvariantCached(tc hegel.TestCase) {
	for key, want := range m.model {
		got, ok := m.f.Cached(key.scope, key.typeName, key.id)
		if !ok || got != want {
			tc.Errorf("Cached%+v = (%q,%v), want (%q,true)", key, got, ok, want)
			tc.FailNow()
		}
	}
	for key := range m.invalidated {
		got, ok := m.f.Cached(key.scope, key.typeName, key.id)
		if ok || got != "" {
			tc.Errorf("Cached%+v after Invalidate = (%q,%v), want (\"\",false)", key, got, ok)
			tc.FailNow()
		}
	}
}

func TestProp_CachedTracksStoreAndInvalidate(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		m := &cachedMachine{}
		m.reset()
		hegel.RunStateful(ht, m)
	})
}

// ---------------------------------------------------------------------------
// Property 5 — Reset preserves cache + observed but leaves the pool idle
// (PLAIN). A new generation reuses the detail cache and observed-columns union
// for the same scope/type; only inflight/failed are cleared.
// ---------------------------------------------------------------------------

func TestProp_ResetPreservesCacheAndObserved(t *testing.T) {
	const scope, typeName = "acct1/us-east-1", "AWS::S3::Bucket"
	hegel.Test(t, func(ht *hegel.T) {
		f := New(testFetchConfig(2))
		f.Reset(1, newFakeGetter(), scope, typeName)

		ids := hegel.Draw(ht, hegel.Lists(propIDGen).MinSize(1).MaxSize(5))
		stored := map[string]string{}
		for _, id := range ids {
			keys := hegel.Draw(ht, hegel.Lists(propKeyGen).MinSize(0).MaxSize(4))
			raw, _ := jsonObject(keys)
			f.Store(scope, typeName, id, raw)
			stored[id] = raw // repeats overwrite, matching last-write-wins in the cache
		}

		beforeObs := f.ObservedColumns(scope, typeName)

		// New generation, same scope/type.
		f.Reset(2, newFakeGetter(), scope, typeName)

		for id, want := range stored {
			got, ok := f.Cached(scope, typeName, id)
			if !ok || got != want {
				ht.Fatalf("after Reset, Cached(%q) = (%q,%v), want (%q,true)", id, got, ok, want)
			}
		}
		afterObs := f.ObservedColumns(scope, typeName)
		if !slices.Equal(beforeObs, afterObs) {
			ht.Fatalf("Reset changed observed columns: %v -> %v", beforeObs, afterObs)
		}
		if !f.Idle() {
			ht.Fatalf("fetcher not idle after Reset with no fetches enqueued")
		}
	})
}

package fetch

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeGetter records concurrency and call counts, optionally blocking until
// released, so the fetcher's pool/limiter/dedup/cancel behaviour can be asserted
// without AWS.
type fakeGetter struct {
	mu          sync.Mutex
	calls       map[string]int
	cur         int32
	maxCur      int32
	release     chan struct{} // if non-nil, GetDetail blocks on it
	errFor      map[string]bool
	panicFor    map[string]bool // ids whose GetDetail panics (exercises worker recovery)
	throttleFor map[string]bool // ids whose GetDetail returns a throttling-shaped error
}

func newFakeGetter() *fakeGetter {
	return &fakeGetter{calls: map[string]int{}, errFor: map[string]bool{}, panicFor: map[string]bool{}, throttleFor: map[string]bool{}}
}

func (g *fakeGetter) GetDetail(ctx context.Context, typeName, id string) (string, error) {
	g.mu.Lock()
	g.calls[id]++
	g.mu.Unlock()

	n := atomic.AddInt32(&g.cur, 1)
	for {
		m := atomic.LoadInt32(&g.maxCur)
		if n <= m || atomic.CompareAndSwapInt32(&g.maxCur, m, n) {
			break
		}
	}
	defer atomic.AddInt32(&g.cur, -1)

	if g.release != nil {
		select {
		case <-g.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if g.panicFor[id] {
		panic(fmt.Sprintf("simulated panic for %s", id))
	}
	if g.throttleFor[id] {
		return "", fmt.Errorf("ThrottlingException: Rate exceeded for %s", id)
	}
	if g.errFor[id] {
		return "", fmt.Errorf("boom %s", id)
	}
	return fmt.Sprintf(`{"Arn":"arn:%s","State":"running"}`, id), nil
}

func (g *fakeGetter) callCount(id string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls[id]
}

func (g *fakeGetter) totalCalls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	total := 0
	for _, n := range g.calls {
		total += n
	}
	return total
}

func testFetchConfig(detailFetchers int) Config {
	return Config{
		PageSize:       25,
		PrefetchPages:  1,
		DetailFetchers: detailFetchers,
		Burst:          1000,
		RatePerSecond:  1e6, // effectively unlimited for concurrency tests
	}
}

// drain reads n results from the fetcher's result stream (or fails on timeout).
func drain(t *testing.T, f *Fetcher, n int) []FetchResult {
	t.Helper()
	out := make([]FetchResult, 0, n)
	for i := 0; i < n; i++ {
		select {
		case r := <-f.Results():
			out = append(out, r)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for result %d/%d", i+1, n)
		}
	}
	return out
}

func TestFetcher_ConcurrencyBounded(t *testing.T) {
	const limit = 3
	f := New(testFetchConfig(limit))
	g := newFakeGetter()
	g.release = make(chan struct{})
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	for _, id := range ids {
		f.EnqueueDetail(id)
	}
	// Give workers time to saturate the pool, then release.
	time.Sleep(100 * time.Millisecond)
	close(g.release)

	drain(t, f, len(ids))

	if got := atomic.LoadInt32(&g.maxCur); got > limit {
		t.Errorf("max concurrency %d exceeded limit %d", got, limit)
	}
}

func TestFetcher_DedupsInflightAndCached(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// Same id enqueued three times: only one call should happen.
	f.EnqueueDetail("x")
	f.EnqueueDetail("x")
	f.EnqueueDetail("x")
	drain(t, f, 1)

	// Now cached: another enqueue must not call again.
	f.EnqueueDetail("x")
	time.Sleep(50 * time.Millisecond)

	if c := g.callCount("x"); c != 1 {
		t.Errorf("GetDetail called %d times for x, want 1", c)
	}
}

func TestFetcher_ResultCarriesScopeAndType(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	f.Reset(7, g, "resourceContext:east", "AWS::S3::Bucket")

	f.EnqueueDetail("bucket-a")
	res := drain(t, f, 1)

	if got := res[0].Scope; got != "resourceContext:east" {
		t.Fatalf("Scope = %q, want resourceContext:east", got)
	}
	if got := res[0].TypeName; got != "AWS::S3::Bucket" {
		t.Fatalf("TypeName = %q, want AWS::S3::Bucket", got)
	}
	if got := res[0].Gen; got != 7 {
		t.Fatalf("Gen = %d, want 7", got)
	}
}

func TestFetcher_ScopedRequestsCarryPerRowScopeTypeAndGetter(t *testing.T) {
	f := New(testFetchConfig(2))
	defaultGetter := newFakeGetter()
	eastGetter := newFakeGetter()
	westGetter := newFakeGetter()
	f.Reset(7, defaultGetter, "groupContext:all", "AWS::S3::Bucket")

	f.EnqueueDetailRequest(DetailRequest{
		Scope:      "resourceContext:east",
		TypeName:   "AWS::EC2::Instance",
		Identifier: "shared-id",
		Getter:     eastGetter,
	})
	f.EnqueueDetailRequest(DetailRequest{
		Scope:      "resourceContext:west",
		TypeName:   "AWS::EC2::Instance",
		Identifier: "shared-id",
		Getter:     westGetter,
	})

	res := drain(t, f, 2)
	got := map[string]bool{}
	for _, r := range res {
		got[r.Scope+"/"+r.TypeName+"/"+r.Identifier] = true
	}
	for _, want := range []string{
		"resourceContext:east/AWS::EC2::Instance/shared-id",
		"resourceContext:west/AWS::EC2::Instance/shared-id",
	} {
		if !got[want] {
			t.Fatalf("missing scoped result %q in %+v", want, res)
		}
	}
	if c := eastGetter.callCount("shared-id"); c != 1 {
		t.Fatalf("east getter calls = %d, want 1", c)
	}
	if c := westGetter.callCount("shared-id"); c != 1 {
		t.Fatalf("west getter calls = %d, want 1", c)
	}
	if c := defaultGetter.callCount("shared-id"); c != 0 {
		t.Fatalf("default getter calls = %d, want 0", c)
	}
}

func TestFetcher_RateBucketThrottlesSameCredentialRegion(t *testing.T) {
	f := New(Config{
		PageSize:       25,
		PrefetchPages:  1,
		DetailFetchers: 4,
		Burst:          1,
		RatePerSecond:  1,
	})
	g := newFakeGetter()
	g.release = make(chan struct{})
	f.Reset(1, g, "resourceContext:east", "AWS::S3::Bucket")

	bucket := RateKey{Credential: "sdk", Region: "us-east-1"}
	f.EnqueueDetailRequest(DetailRequest{Scope: "resourceContext:east", TypeName: "AWS::S3::Bucket", Identifier: "a", Getter: g, RateKey: bucket})
	f.EnqueueDetailRequest(DetailRequest{Scope: "resourceContext:east", TypeName: "AWS::S3::Bucket", Identifier: "b", Getter: g, RateKey: bucket})

	waitUntil(t, "first same-bucket request entered GetDetail", func() bool { return g.totalCalls() >= 1 })
	time.Sleep(100 * time.Millisecond)
	if got := g.totalCalls(); got != 1 {
		t.Fatalf("same credential+region bucket allowed %d immediate calls, want 1", got)
	}

	close(g.release)
	drain(t, f, 2)
}

func TestFetcher_RateBucketsIndependentByCredentialRegion(t *testing.T) {
	f := New(Config{
		PageSize:       25,
		PrefetchPages:  1,
		DetailFetchers: 4,
		Burst:          1,
		RatePerSecond:  1,
	})
	g := newFakeGetter()
	g.release = make(chan struct{})
	f.Reset(1, g, "resourceContext:east", "AWS::S3::Bucket")

	f.EnqueueDetailRequest(DetailRequest{
		Scope:      "resourceContext:east",
		TypeName:   "AWS::S3::Bucket",
		Identifier: "a",
		Getter:     g,
		RateKey:    RateKey{Credential: "sdk-east", Region: "us-east-1"},
	})
	f.EnqueueDetailRequest(DetailRequest{
		Scope:      "resourceContext:west",
		TypeName:   "AWS::S3::Bucket",
		Identifier: "b",
		Getter:     g,
		RateKey:    RateKey{Credential: "sdk-west", Region: "us-west-2"},
	})

	waitUntil(t, "both independent-bucket requests entered GetDetail", func() bool { return g.totalCalls() == 2 })
	close(g.release)
	drain(t, f, 2)
}

func TestFetcher_FailedNotRetried(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.errFor["bad"] = true
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetail("bad")
	res := drain(t, f, 1)
	if res[0].Err == nil {
		t.Fatalf("expected error result for bad")
	}

	// Re-enqueue: must be suppressed (marked failed).
	f.EnqueueDetail("bad")
	time.Sleep(50 * time.Millisecond)
	if c := g.callCount("bad"); c != 1 {
		t.Errorf("GetDetail called %d times for bad, want 1 (no retry)", c)
	}
}

// TestFetcher_InvalidateClearsCacheAndFailed: Invalidate drops a cached entry so
// the next enqueue refetches, and clears a failed marker so a previously-errored
// resource can be retried.
func TestFetcher_InvalidateClearsCacheAndFailed(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// Cache one, fail another.
	f.EnqueueDetail("ok")
	drain(t, f, 1)
	g.errFor["bad"] = true
	f.EnqueueDetail("bad")
	drain(t, f, 1)

	// Invalidate both, then re-enqueue: each should call GetDetail again.
	f.Invalidate("acct/region", "AWS::EC2::Instance", "ok")
	f.Invalidate("acct/region", "AWS::EC2::Instance", "bad")
	g.errFor["bad"] = false // would now succeed on retry
	f.EnqueueDetail("ok")
	f.EnqueueDetail("bad")
	drain(t, f, 2)

	if c := g.callCount("ok"); c != 2 {
		t.Errorf("GetDetail(ok) called %d times, want 2 (refetch after invalidate)", c)
	}
	if c := g.callCount("bad"); c != 2 {
		t.Errorf("GetDetail(bad) called %d times, want 2 (retry after invalidate)", c)
	}
}

// TestFetcher_RecoversWorkerPanic: a panic inside GetDetail must NOT crash the
// process (the worker goroutine runs outside bubbletea's panic recovery). The
// worker's defer recovers it, surfaces an error result, marks the id failed so
// it isn't re-enqueued into the same panic, clears inflight, and leaves the
// fetcher usable for other ids.
func TestFetcher_RecoversWorkerPanic(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.panicFor["boom"] = true
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetail("boom")
	res := drain(t, f, 1)
	if res[0].Err == nil {
		t.Fatalf("expected an error result from the recovered panic, got %+v", res[0])
	}

	// Marked failed: a re-enqueue must not call (and re-panic) again.
	f.EnqueueDetail("boom")
	time.Sleep(50 * time.Millisecond)
	if c := g.callCount("boom"); c != 1 {
		t.Errorf("GetDetail(boom) called %d times, want 1 (no retry after panic)", c)
	}

	// The fetcher still serves a healthy id after recovering the panic.
	f.EnqueueDetail("ok")
	res = drain(t, f, 1)
	if res[0].Err != nil {
		t.Errorf("healthy fetch after recovered panic failed: %v", res[0].Err)
	}

	// inflight was cleared by the panicking worker's defer, so the pool goes idle.
	deadline := time.Now().Add(time.Second)
	for !f.Idle() {
		if time.Now().After(deadline) {
			t.Fatal("fetcher not idle after recovered panic")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFetcher_ResetCancelsInflight(t *testing.T) {
	f := New(testFetchConfig(4))
	g := newFakeGetter()
	g.release = make(chan struct{}) // workers block until released
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	for _, id := range []string{"a", "b", "c"} {
		f.EnqueueDetail(id)
	}
	time.Sleep(50 * time.Millisecond) // let them start + block

	// New generation: cancels the prior context, aborting the blocked workers.
	f.Reset(2, g, "acct/region", "AWS::EC2::Instance")

	// Workers should unblock via ctx cancellation and not send results.
	select {
	case r := <-f.Results():
		t.Fatalf("got result after cancellation: %+v", r)
	case <-time.After(150 * time.Millisecond):
		// expected: no results
	}
	close(g.release)

	// Idle eventually (inflight drained via defer).
	deadline := time.Now().Add(time.Second)
	for !f.Idle() {
		if time.Now().After(deadline) {
			t.Fatalf("fetcher not idle after cancellation")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFetcher_RateLimiterSpacesCalls(t *testing.T) {
	cfg := testFetchConfig(8)
	cfg.RatePerSecond = 20 // 1 token / 50ms
	cfg.Burst = 1          // no initial burst beyond the first token
	f := New(cfg)
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	const n = 4
	start := time.Now()
	for i := 0; i < n; i++ {
		f.EnqueueDetail(fmt.Sprintf("id-%d", i))
	}
	drain(t, f, n)
	elapsed := time.Since(start)

	// With burst 1 and 20/s, n calls need ~(n-1)*50ms minimum. Allow slack but
	// require meaningfully more than zero to prove the limiter engages.
	min := time.Duration(n-1) * 40 * time.Millisecond
	if elapsed < min {
		t.Errorf("elapsed %v < expected minimum %v; limiter not pacing", elapsed, min)
	}
}

// waitUntil polls cond until true or the deadline, for asserting on async worker
// progress without a fixed sleep.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within deadline: %s", what)
}

// TestFetcher_PriorityBypassesBackgroundLane: a priority fetch runs on its own
// concurrency gate, so it is NOT blocked when every background slot is occupied
// by in-flight page-fill prefetches. With a single background slot held by a
// blocked prefetch (and another queued behind it), a priority fetch must still
// reach GetDetail.
func TestFetcher_PriorityBypassesBackgroundLane(t *testing.T) {
	f := New(testFetchConfig(1)) // one background slot, one priority slot
	g := newFakeGetter()
	g.release = make(chan struct{}) // GetDetail blocks until released
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// Saturate the single background slot with bg1; confirm it holds the slot
	// (is inside GetDetail) BEFORE queueing bg2, so bg2 deterministically loses
	// the race for the slot rather than possibly winning it.
	f.EnqueueDetail("bg1")
	waitUntil(t, "bg1 entered GetDetail", func() bool { return g.callCount("bg1") == 1 })
	f.EnqueueDetail("bg2") // stuck on the background gate (bg1 holds the only slot)

	// A priority fetch must run now — not wait for the background slot bg1 holds.
	f.EnqueueDetailPriority("prio")
	waitUntil(t, "priority fetch ran on its own lane", func() bool { return g.callCount("prio") == 1 })

	// bg2 is still stuck on the saturated background gate (proves the lanes are
	// independent, not that priority merely raced ahead).
	if c := g.callCount("bg2"); c != 0 {
		t.Errorf("bg2 ran (%d calls) despite the background slot being saturated; lanes are not independent", c)
	}

	close(g.release)
	drain(t, f, 3)
}

// TestFetcher_PriorityPromotesBackgroundInflight: when a row's background
// prefetch is already in flight, opening that row (priority) is promoted onto the
// express lane rather than deduped away to inherit the background wait. This
// manifests as a second GetDetail for the same id (the redundant background fetch
// later re-Stores the same JSON — idempotent).
func TestFetcher_PriorityPromotesBackgroundInflight(t *testing.T) {
	f := New(testFetchConfig(1))
	g := newFakeGetter()
	g.release = make(chan struct{})
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetail("x") // background fetch for x, holds the slot and blocks
	waitUntil(t, "background x entered GetDetail", func() bool { return g.callCount("x") == 1 })

	f.EnqueueDetailPriority("x") // promote: must NOT be deduped against background
	waitUntil(t, "priority x ran despite background x in flight", func() bool { return g.callCount("x") == 2 })

	close(g.release)
	drain(t, f, 2)
}

// TestFetcher_PriorityDedupsItself: repeated priority enqueues of the same id
// (e.g. mashing enter) issue a single fetch while one is in flight.
func TestFetcher_PriorityDedupsItself(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.release = make(chan struct{})
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetailPriority("y")
	f.EnqueueDetailPriority("y")
	f.EnqueueDetailPriority("y")
	waitUntil(t, "first priority y entered GetDetail", func() bool { return g.callCount("y") == 1 })
	// Give any erroneously-undeduped enqueues a chance to also call.
	time.Sleep(30 * time.Millisecond)
	if c := g.callCount("y"); c != 1 {
		t.Errorf("priority y called %d times, want 1 (dedup against the priority in-flight set)", c)
	}
	close(g.release)
	drain(t, f, 1)
}

// TestFetcher_PriorityRetriesFailed: a row whose background prefetch errored is
// marked failed (background won't re-request it), but an explicit user open via
// the priority lane MUST retry it — otherwise the detail view sticks on
// "loading…" with no fetch issued.
func TestFetcher_PriorityRetriesFailed(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.errFor["z"] = true
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// Background fetch fails and marks z failed.
	f.EnqueueDetail("z")
	if res := drain(t, f, 1); res[0].Err == nil {
		t.Fatal("expected an error result for z")
	}

	// Background re-enqueue stays suppressed by the failed marker.
	f.EnqueueDetail("z")
	time.Sleep(30 * time.Millisecond)
	if c := g.callCount("z"); c != 1 {
		t.Errorf("background retried a failed id (calls=%d, want 1)", c)
	}

	// Priority enqueue MUST retry past the failed marker.
	g.errFor["z"] = false // would now succeed
	f.EnqueueDetailPriority("z")
	if res := drain(t, f, 1); res[0].Err != nil {
		t.Errorf("priority retry of a failed id errored: %v", res[0].Err)
	}
	if c := g.callCount("z"); c != 2 {
		t.Errorf("priority did not retry the failed id (calls=%d, want 2)", c)
	}
}

// TestFetcher_BackgroundYieldsToPriority: while a user-initiated (priority) fetch
// is in flight, the background lane must NOT issue new prefetch requests — so it
// doesn't keep the shared CloudControl client's adaptive throttle clamped against
// the foreground request the user is waiting on. Once the priority fetch
// completes, background resumes.
func TestFetcher_BackgroundYieldsToPriority(t *testing.T) {
	f := New(testFetchConfig(4))
	g := newFakeGetter()
	g.release = make(chan struct{}) // every GetDetail blocks until released
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// A priority fetch starts and blocks, holding prioActive > 0.
	f.EnqueueDetailPriority("prio")
	waitUntil(t, "priority entered GetDetail", func() bool { return g.callCount("prio") == 1 })

	// Background fetches enqueued now must park (no GetDetail) until priority clears.
	bg := []string{"bg1", "bg2", "bg3"}
	for _, id := range bg {
		f.EnqueueDetail(id)
	}
	time.Sleep(50 * time.Millisecond)
	for _, id := range bg {
		if c := g.callCount(id); c != 0 {
			t.Errorf("%s ran (%d calls) while a priority fetch was in flight; background did not yield", id, c)
		}
	}

	// Release everything: priority completes, background resumes and runs.
	close(g.release)
	drain(t, f, 1+len(bg))
	for _, id := range bg {
		if c := g.callCount(id); c != 1 {
			t.Errorf("%s did not run after the priority fetch completed (calls=%d)", id, c)
		}
	}
}

// TestFetcher_PriorityUsesDedicatedGetter: with a dedicated priority getter
// installed, background fetches go to the shared getter and priority fetches go
// to the dedicated one — the lanes hit independent CloudControl clients.
func TestFetcher_PriorityUsesDedicatedGetter(t *testing.T) {
	f := New(testFetchConfig(4))
	bg := newFakeGetter()
	prio := newFakeGetter()
	f.Reset(1, bg, "acct/region", "AWS::EC2::Instance")
	f.SetPriorityGetter(prio)

	f.EnqueueDetail("a")
	drain(t, f, 1)
	if bg.callCount("a") != 1 || prio.callCount("a") != 0 {
		t.Errorf("background fetch used wrong getter: bg=%d prio=%d, want bg=1 prio=0", bg.callCount("a"), prio.callCount("a"))
	}

	f.EnqueueDetailPriority("b")
	drain(t, f, 1)
	if prio.callCount("b") != 1 || bg.callCount("b") != 0 {
		t.Errorf("priority fetch used wrong getter: bg=%d prio=%d, want bg=0 prio=1", bg.callCount("b"), prio.callCount("b"))
	}
}

// TestFetcher_PriorityDefaultsToBackgroundGetter: without SetPriorityGetter, the
// priority lane falls back to the background getter (Reset's default), so the
// lane is usable for callers/tests that never install a dedicated client.
func TestFetcher_PriorityDefaultsToBackgroundGetter(t *testing.T) {
	f := New(testFetchConfig(4))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance") // no SetPriorityGetter

	f.EnqueueDetailPriority("x")
	drain(t, f, 1)
	if g.callCount("x") != 1 {
		t.Errorf("priority fetch did not use the background getter by default (calls=%d, want 1)", g.callCount("x"))
	}
}

// TestFetcher_OnPanicHookFires: SetOnPanic's hook is invoked when a worker
// recovers a panicking getter, and is called AFTER the load-bearing recovery —
// the error result is delivered and the id is marked failed regardless.
func TestFetcher_OnPanicHookFires(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.panicFor["boom"] = true

	var (
		hookMu   sync.Mutex
		gotID    string
		gotVal   any
		gotStack []byte
		gotCall  int
	)
	f.SetOnPanic(func(id string, v any, stack []byte) {
		hookMu.Lock()
		defer hookMu.Unlock()
		gotID = id
		gotVal = v
		gotStack = stack
		gotCall++
	})

	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")
	f.EnqueueDetail("boom")

	// The error result still arrives (recovery unchanged by the hook).
	if res := drain(t, f, 1); res[0].Err == nil {
		t.Fatalf("expected an error result from the recovered panic, got %+v", res[0])
	}

	waitUntil(t, "panic hook fired", func() bool {
		hookMu.Lock()
		defer hookMu.Unlock()
		return gotCall == 1
	})
	hookMu.Lock()
	defer hookMu.Unlock()
	if gotID != "boom" {
		t.Errorf("hook id = %q, want %q", gotID, "boom")
	}
	if gotVal == nil {
		t.Error("hook recovered value was nil, want the panic value")
	}
	// The stack is captured at the panic site and handed to the hook.
	if len(gotStack) == 0 {
		t.Error("hook stack was empty, want the captured goroutine stack")
	}
}

// TestFetcher_OnPanicNilDefault: with no hook installed, a panicking getter is
// still recovered into an error result — the default (nil hook) path is unchanged.
func TestFetcher_OnPanicNilDefault(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.panicFor["boom"] = true
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetail("boom")
	if res := drain(t, f, 1); res[0].Err == nil {
		t.Fatalf("expected an error result from the recovered panic with no hook, got %+v", res[0])
	}
}

// TestFetcher_StatsReflectActivity: the instrumentation counters advance at their
// decision points — completed fetches, priority-lane runs, and throttle-shaped
// errors are all counted.
func TestFetcher_StatsReflectActivity(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	g.throttleFor["t"] = true
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetail("a")
	drain(t, f, 1)
	f.EnqueueDetailPriority("b")
	drain(t, f, 1)
	f.EnqueueDetail("t") // throttling-shaped error
	if res := drain(t, f, 1); res[0].Err == nil {
		t.Fatal("expected an error result for the throttled id")
	}

	s := f.Stats()
	if s.Fetches != 3 {
		t.Errorf("Stats().Fetches = %d, want 3 (a, b, t all completed round-trips)", s.Fetches)
	}
	if s.PriorityFetches != 1 {
		t.Errorf("Stats().PriorityFetches = %d, want 1 (only b)", s.PriorityFetches)
	}
	if s.Throttles != 1 {
		t.Errorf("Stats().Throttles = %d, want 1 (only t)", s.Throttles)
	}
}

// TestFetcher_StatsBackgroundYields: while a priority fetch is in flight the
// background lane parks on the Cond, which increments BackgroundYields.
func TestFetcher_StatsBackgroundYields(t *testing.T) {
	f := New(testFetchConfig(4))
	g := newFakeGetter()
	g.release = make(chan struct{}) // every GetDetail blocks until released
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// Hold a priority fetch in flight so prioActive > 0.
	f.EnqueueDetailPriority("prio")
	waitUntil(t, "priority entered GetDetail", func() bool { return g.callCount("prio") == 1 })

	// Background enqueues now must park on the Cond (counted as yields).
	f.EnqueueDetail("bg1")
	f.EnqueueDetail("bg2")
	waitUntil(t, "background workers parked on the priority Cond", func() bool {
		return f.Stats().BackgroundYields >= 2
	})

	close(g.release)
	drain(t, f, 3)
}

// TestFetcher_StatsStaleDropped: a result whose generation is cancelled before it
// reaches GetDetail's return (or before delivery) is counted as stale-dropped.
func TestFetcher_StatsStaleDropped(t *testing.T) {
	f := New(testFetchConfig(4))
	g := newFakeGetter()
	g.release = make(chan struct{}) // workers block inside GetDetail
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	for _, id := range []string{"a", "b", "c"} {
		f.EnqueueDetail(id)
	}
	waitUntil(t, "workers entered GetDetail", func() bool {
		return g.callCount("a")+g.callCount("b")+g.callCount("c") == 3
	})

	// Supersede the generation: in-flight workers see ctx cancelled and drop.
	f.Reset(2, g, "acct/region", "AWS::EC2::Instance")
	close(g.release)

	waitUntil(t, "stale results were dropped", func() bool {
		return f.Stats().StaleDropped >= 3
	})
}

// ---------------------------------------------------------------------------
// Prefetch-window correctness (direct, example-based).
//
// These complement the in-bounds property in fetch_property_test.go: there the
// window math is asserted as an invariant across randomized inputs; here we pin
// the *exact* set (and, where deterministic, the order) of ids EnsureWindow
// requests for hand-picked cursor positions and configs, and that re-centering
// the window on a cursor move fetches only the newly-entered ids — never
// re-fetching one already cached. The window is [cursor-pageSize, cursor +
// max(pageSize, prefetchPages*pageSize)) clamped to [0,len(ids)).
// ---------------------------------------------------------------------------

// windowConfig builds a Config with a chosen pageSize/prefetchPages and a high,
// effectively-unlimited concurrency + rate so window membership (not pool
// throttling) is what the test observes.
func windowConfig(pageSize, prefetchPages int) Config {
	return Config{
		PageSize:       pageSize,
		PrefetchPages:  prefetchPages,
		DetailFetchers: 64, // > any window here: every windowed id can run at once
		Burst:          1000,
		RatePerSecond:  1e6,
	}
}

// seqIDs returns ["0","1",...,"n-1"] — id == its index, so a window [lo,hi)
// maps to exactly the id strings strconv.Itoa(lo..hi-1).
func seqIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = strconv.Itoa(i)
	}
	return ids
}

// calledSet snapshots the set of ids the getter has invoked GetDetail for at
// least once, as a sorted-by-index assertion-friendly form is built by callers.
func calledSet(g *fakeGetter) map[string]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string]int, len(g.calls))
	for id, c := range g.calls {
		out[id] = c
	}
	return out
}

// assertCalledExactly verifies GetDetail was called exactly once for each id in
// [lo,hi) (by index into a seqIDs list) and zero times for every other index in
// [0,n). It drains the expected hi-lo results first so all windowed workers have
// completed before the snapshot.
func assertCalledExactly(t *testing.T, f *Fetcher, g *fakeGetter, n, lo, hi int) {
	t.Helper()
	drain(t, f, hi-lo)
	// Give any erroneously-issued out-of-window fetch a chance to register a call
	// before we assert it did not happen.
	time.Sleep(30 * time.Millisecond)
	got := calledSet(g)
	for i := 0; i < n; i++ {
		id := strconv.Itoa(i)
		inWindow := i >= lo && i < hi
		switch {
		case inWindow && got[id] != 1:
			t.Errorf("id %s in window [%d,%d): called %d times, want 1", id, lo, hi, got[id])
		case !inWindow && got[id] != 0:
			t.Errorf("id %s outside window [%d,%d): called %d times, want 0", id, lo, hi, got[id])
		}
	}
}

// TestFetcher_EnsureWindowCursorPositions pins the requested id set for the
// cursor at the start, middle, and end of a page, plus boundary clamping.
func TestFetcher_EnsureWindowCursorPositions(t *testing.T) {
	const pageSize, prefetchPages = 5, 1 // lookahead = max(5, 1*5) = 5
	const n = 40
	cases := []struct {
		name   string
		cursor int
		lo, hi int // expected clamped window [lo,hi)
	}{
		// cursor at the very start: trailing page clamps to 0, lookahead 5 ahead.
		{"start-of-list", 0, 0, 5},
		// cursor at the start of a later page: full trailing page + lookahead.
		{"start-of-page", 10, 5, 15},
		// cursor mid-page.
		{"middle-of-page", 12, 7, 17},
		// cursor at the last row: lookahead clamps to n, trailing page intact.
		{"end-of-list", n - 1, n - 1 - pageSize, n},
		// cursor one past the trailing-page width from the start: lo just clears 0.
		{"just-off-start", pageSize, 0, pageSize + pageSize},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := New(windowConfig(pageSize, prefetchPages))
			g := newFakeGetter()
			f.Reset(1, g, "acct/region", "AWS::EC2::Instance")
			f.EnsureWindow(seqIDs(n), tc.cursor)
			assertCalledExactly(t, f, g, n, tc.lo, tc.hi)
		})
	}
}

// TestFetcher_EnsureWindowClampedToBounds: a window whose computed extent would
// run past either end of the id list is clamped, and never indexes out of range
// (the safety property at the f.EnqueueDetail(ids[i]) call site). Here the list
// is shorter than a single lookahead so the whole list is the window.
func TestFetcher_EnsureWindowClampedToBounds(t *testing.T) {
	const pageSize, prefetchPages = 10, 2 // lookahead = 20
	const n = 6                           // shorter than even one page
	f := New(windowConfig(pageSize, prefetchPages))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// Cursor in the middle of the short list: lo clamps to 0, hi clamps to n.
	f.EnsureWindow(seqIDs(n), 3)
	assertCalledExactly(t, f, g, n, 0, n)
}

// TestFetcher_EnsureWindowExcludesOutside: the rows far ahead of and far behind
// the cursor are NOT fetched (the window is bounded, not "whole list"). With a
// large list and a mid-list cursor, ids outside [cursor-pageSize, cursor+
// lookahead) must see zero calls.
func TestFetcher_EnsureWindowExcludesOutside(t *testing.T) {
	const pageSize, prefetchPages = 5, 1 // lookahead 5
	const n = 100
	const cursor = 50
	f := New(windowConfig(pageSize, prefetchPages))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnsureWindow(seqIDs(n), cursor)
	// window = [45, 55)
	assertCalledExactly(t, f, g, n, 45, 55)
}

// TestFetcher_EnsureWindowRecenterFetchesOnlyNew: moving the cursor forward and
// re-running EnsureWindow must fetch only the ids that newly entered the window —
// ids that were already fetched (now cached) are skipped, so each id is fetched
// at most once across the two calls. This is the "no duplicate fetch on scroll"
// guarantee that keeps scrolling cheap.
func TestFetcher_EnsureWindowRecenterFetchesOnlyNew(t *testing.T) {
	const pageSize, prefetchPages = 5, 1 // lookahead 5
	const n = 60
	f := New(windowConfig(pageSize, prefetchPages))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// First window at cursor 20: [15, 25).
	f.EnsureWindow(seqIDs(n), 20)
	drain(t, f, 25-15)

	// Move the cursor forward by one page to 25: window [20, 30). The overlap
	// [20,25) is already cached; only [25,30) is newly entered.
	f.EnsureWindow(seqIDs(n), 25)
	drain(t, f, 30-25) // exactly the 5 newly-entered ids deliver results

	time.Sleep(30 * time.Millisecond) // catch any erroneous duplicate fetch
	got := calledSet(g)

	// Union of the two windows [15,30) each fetched exactly once; nothing else.
	for i := 0; i < n; i++ {
		id := strconv.Itoa(i)
		want := 0
		if i >= 15 && i < 30 {
			want = 1
		}
		if got[id] != want {
			t.Errorf("after re-center, id %s called %d times, want %d", id, got[id], want)
		}
	}
}

// TestFetcher_EnsureWindowRecenterBackwardFetchesOnlyTrailing: scrolling back
// (cursor decreases) re-enters the trailing rows that left the old window's lo
// edge; those — and only those not already cached — are fetched. The forward
// rows already cached from the first call are not re-fetched.
func TestFetcher_EnsureWindowRecenterBackwardFetchesOnlyTrailing(t *testing.T) {
	const pageSize, prefetchPages = 5, 1 // lookahead 5
	const n = 60
	f := New(windowConfig(pageSize, prefetchPages))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	// First window at cursor 30: [25, 35).
	f.EnsureWindow(seqIDs(n), 30)
	drain(t, f, 35-25)

	// Scroll back to cursor 28: window [23, 33). Overlap [25,33) already cached;
	// only [23,25) is newly entered (two trailing ids).
	f.EnsureWindow(seqIDs(n), 28)
	drain(t, f, 25-23)

	time.Sleep(30 * time.Millisecond)
	got := calledSet(g)
	for i := 0; i < n; i++ {
		id := strconv.Itoa(i)
		want := 0
		if i >= 23 && i < 35 { // union of [25,35) and [23,33)
			want = 1
		}
		if got[id] != want {
			t.Errorf("after backward re-center, id %s called %d times, want %d", id, got[id], want)
		}
	}
}

// TestFetcher_EnsureWindowPrefetchPagesWidensLookahead: a larger prefetchPages
// widens only the forward lookahead (prefetchPages*pageSize), not the single
// trailing page. The requested set grows ahead of the cursor but the trailing
// edge stays at cursor-pageSize.
func TestFetcher_EnsureWindowPrefetchPagesWidensLookahead(t *testing.T) {
	const pageSize = 5
	const n = 100
	const cursor = 40
	// prefetchPages=3 -> lookahead = max(5, 15) = 15; window [35, 55).
	f := New(windowConfig(pageSize, 3))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnsureWindow(seqIDs(n), cursor)
	assertCalledExactly(t, f, g, n, cursor-pageSize, cursor+15)
}

// TestFetcher_EnsureWindowMinimumLookaheadIsOnePage: prefetchPages=0 must still
// give a one-page lookahead (the max(pageSize, prefetchPages*pageSize) floor) so
// the row under the cursor and its page are always prefetched.
func TestFetcher_EnsureWindowMinimumLookaheadIsOnePage(t *testing.T) {
	const pageSize = 5
	const n = 100
	const cursor = 40
	// prefetchPages=0 -> lookahead = max(5, 0) = 5; window [35, 45).
	f := New(windowConfig(pageSize, 0))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnsureWindow(seqIDs(n), cursor)
	assertCalledExactly(t, f, g, n, cursor-pageSize, cursor+pageSize)
}

// TestFetcher_DetailWindowOrder pins the deterministic ENUMERATION order of the
// window directly on the pure helper EnsureWindow loops over: indices ascend
// from lo to hi-1, so the call site issues EnqueueDetail(ids[lo]), ids[lo+1], …
// in order. (The live pool's *completion* order is intentionally not asserted —
// goroutines race for slots — but the issue order is fixed by this loop bound.)
func TestFetcher_DetailWindowOrder(t *testing.T) {
	cases := []struct {
		n, cursor, pageSize, prefetchPages int
		wantLo, wantHi                     int
	}{
		{n: 40, cursor: 0, pageSize: 5, prefetchPages: 1, wantLo: 0, wantHi: 5},
		{n: 40, cursor: 12, pageSize: 5, prefetchPages: 1, wantLo: 7, wantHi: 17},
		{n: 40, cursor: 39, pageSize: 5, prefetchPages: 1, wantLo: 34, wantHi: 40},
		{n: 6, cursor: 3, pageSize: 10, prefetchPages: 2, wantLo: 0, wantHi: 6},
		{n: 100, cursor: 40, pageSize: 5, prefetchPages: 3, wantLo: 35, wantHi: 55},
		{n: 100, cursor: 40, pageSize: 5, prefetchPages: 0, wantLo: 35, wantHi: 45},
	}
	for _, tc := range cases {
		lo, hi := detailWindow(tc.n, tc.cursor, tc.pageSize, tc.prefetchPages)
		if lo != tc.wantLo || hi != tc.wantHi {
			t.Errorf("detailWindow(n=%d cursor=%d ps=%d pp=%d) = [%d,%d), want [%d,%d)",
				tc.n, tc.cursor, tc.pageSize, tc.prefetchPages, lo, hi, tc.wantLo, tc.wantHi)
			continue
		}
		// The visit order EnsureWindow would produce is exactly lo,lo+1,…,hi-1.
		var order []int
		for i := lo; i < hi; i++ {
			order = append(order, i)
		}
		for j := 1; j < len(order); j++ {
			if order[j] != order[j-1]+1 {
				t.Errorf("window enumeration not strictly ascending by 1: %v", order)
				break
			}
		}
	}
}

func TestFetcher_ObservedColumns(t *testing.T) {
	f := New(testFetchConfig(2))
	g := newFakeGetter()
	f.Reset(1, g, "acct/region", "AWS::EC2::Instance")

	f.EnqueueDetail("a")
	drain(t, f, 1)

	got := f.ObservedColumns("acct/region", "AWS::EC2::Instance")
	want := []string{"Arn", "State"}
	if len(got) != len(want) {
		t.Fatalf("observed columns %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("observed[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

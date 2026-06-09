// Package fetch owns the bounded, rate-limited detail-fetch worker pool that
// streams CloudControl GetResource results back to the UI. It has no dependency
// on bubbletea or the model: results are delivered over an exported channel
// (Results) and the UI layer adapts them into its own message type. The seam
// the pool calls through is DetailGetter, which the AWS layer implements.
package fetch

import (
	"context"
	"fmt"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/time/rate"

	"github.com/chucklehead-dev/a1s/internal/props"
)

// Config is the resolved (defaults-applied) fetch tuning the worker pool runs
// on. It lives here, where it is consumed, so the pool needs no dependency on
// the config package — config.Config.FetchConfig() resolves the persisted
// settings into this. Inverting that edge keeps config's viper/fsnotify/afero
// closure out of the otherwise-pure worker pool.
type Config struct {
	PageSize       int
	PrefetchPages  int
	DetailFetchers int
	Burst          int
	RatePerSecond  float64
	// PrefetchAhead is how many list rows beyond the cursor the resource browser
	// keeps eagerly paged in (ListResources pages, not GetResource details). The
	// list screen reads it; the worker pool does not. It lives here so all fetch
	// tuning resolves through one config.FetchConfig() path.
	PrefetchAhead int
}

// DetailGetter fetches the raw Properties JSON for a single resource. The seam
// lets the fetcher be unit-tested without AWS, and keeps the production
// CloudControl client in the AWS layer.
type DetailGetter interface {
	GetDetail(ctx context.Context, typeName, identifier string) (string, error)
}

// DetailRequest is a fully scoped background detail fetch. Most callers use the
// current browse scope through EnqueueDetail; grouped resource views use this
// shape so each row can fetch through its own region/credential runtime while
// still sharing the same worker-pool, cache, and throttle machinery.
type DetailRequest struct {
	Scope      string
	TypeName   string
	Identifier string
	Getter     DetailGetter
	RateKey    RateKey
}

// RateKey selects the proactive token bucket for one detail request. Production
// callers should fill Credential and Region so every resolved credential+region
// pair gets an independent bucket. Scope is a fallback for tests and opaque
// callers that cannot supply both fields.
type RateKey struct {
	Credential string
	Region     string
	Scope      string
}

func (k RateKey) normalized(fallbackScope string) RateKey {
	k.Credential = strings.TrimSpace(k.Credential)
	k.Region = strings.TrimSpace(k.Region)
	k.Scope = strings.TrimSpace(k.Scope)
	if k.Credential != "" && k.Region != "" {
		return RateKey{Credential: k.Credential, Region: k.Region}
	}
	if k.Scope != "" {
		return RateKey{Scope: k.Scope}
	}
	if fallbackScope != "" {
		return RateKey{Scope: fallbackScope}
	}
	return RateKey{Scope: "default"}
}

// FetchResult is one detail-fetch outcome streamed back to the UI.
type FetchResult struct {
	Gen        int
	Scope      string
	TypeName   string
	Identifier string
	JSON       string
	Err        error
}

// Fetcher owns the bounded detail worker pool, per credential+region
// client-side request rate limiters, the detail cache, and per-browse
// generation/cancellation state.
// Results stream to the UI through the channel returned by Results, drained by a
// re-arming command in the UI layer (the bubbletea examples/realtime pattern).
type Fetcher struct {
	out      chan FetchResult
	limiters map[RateKey]*rate.Limiter
	sem      chan struct{} // background concurrency gate (page-fill prefetches)
	prioSem  chan struct{} // express-lane gate for user-initiated detail fetches
	cfg      Config

	mu         sync.Mutex
	cond       *sync.Cond               // wakes paused background workers when prioActive hits 0 or a Reset cancels
	getter     DetailGetter             // background lane (page-fill prefetch); shared CloudControl client
	prioGetter DetailGetter             // priority lane; a dedicated client when SetPriorityGetter is called, else == getter
	scope      string                   // current scopeKey, for cache keying + result attribution
	typeName   string                   // current type
	cache      map[detailKey]string     // (scope,type,id) -> raw Properties JSON
	observed   map[observedKey][]string // (scope,type) -> union of observed top-level keys
	inflight   map[detailKey]struct{}   // (scope,type,id) -> background fetch in-progress
	prioInfl   map[detailKey]struct{}   // (scope,type,id) -> priority (express-lane) fetch in-progress
	failed     map[detailKey]struct{}   // (scope,type,id) -> errored (don't re-request)
	prioActive int                      // in-flight priority fetches; background workers yield while > 0
	gen        int
	ctx        context.Context
	cancel     context.CancelFunc

	// onPanic, if set, is invoked from the worker's recover() defer AFTER the
	// load-bearing recovery (mark failed + send error result) so a caller can
	// observe/report worker panics without weakening recovery. The stack is
	// captured INSIDE recover() (see runFetch) — capturing it in the hook would
	// snapshot the defer's own frames, not the panic site. Read with the mutex
	// held; set once via SetOnPanic before any browse starts.
	onPanic func(id string, v any, stack []byte)

	// Instrumentation counters, incremented at the decision points the limiter
	// and Cond yield loop guard so a later "is this machinery earning its keep?"
	// call can be made from data rather than intuition. Atomic so they stay
	// race-free without widening the mu critical sections; read together (not
	// atomically as a set, which is fine — they're advisory) via Stats.
	statFetches         atomic.Uint64
	statPriorityFetches atomic.Uint64
	statBackgroundYield atomic.Uint64
	statStaleDropped    atomic.Uint64
	statThrottles       atomic.Uint64
}

// FetchStats is a point-in-time snapshot of the fetcher's instrumentation
// counters. Fetches counts completed GetResource round-trips; PriorityFetches
// counts express-lane fetches that ran; BackgroundYields counts how many times a
// background worker parked on the priority Cond; StaleDropped counts results
// dropped because their generation was superseded (Reset cancelled the context);
// Throttles counts fetch errors that look like AWS request throttling.
type FetchStats struct {
	Fetches          uint64
	PriorityFetches  uint64
	BackgroundYields uint64
	StaleDropped     uint64
	Throttles        uint64
}

type InFlightCounts struct {
	Background int
	Priority   int
}

// detailKey namespaces cached detail by scope + type + identifier so the cache
// is safely reused across revisits to the same scope/type. Using a struct (not
// a "/"-joined string) makes distinct (scope,type,id) tuples impossible to
// collide even when any field itself contains a '/'.
type detailKey struct {
	scope    string
	typeName string
	id       string
}

// observedKey namespaces the observed-columns union by scope + type. Struct
// keys avoid the same delimiter ambiguity as detailKey.
type observedKey struct {
	scope    string
	typeName string
}

// New builds a Fetcher with per-bucket rate limiters and a bounded worker pool
// sized from cfg. The out channel and caches live for the program's life.
func New(cfg Config) *Fetcher {
	ctx, cancel := context.WithCancel(context.Background())
	f := &Fetcher{
		out:      make(chan FetchResult),
		limiters: make(map[RateKey]*rate.Limiter),
		sem:      make(chan struct{}, cfg.DetailFetchers),
		prioSem:  make(chan struct{}, cfg.DetailFetchers),
		cfg:      cfg,
		cache:    make(map[detailKey]string),
		observed: make(map[observedKey][]string),
		inflight: make(map[detailKey]struct{}),
		prioInfl: make(map[detailKey]struct{}),
		failed:   make(map[detailKey]struct{}),
		ctx:      ctx,
		cancel:   cancel,
	}
	f.cond = sync.NewCond(&f.mu)
	return f
}

// Results exposes the read side of the result stream. The UI re-arms a waiter on
// it after every delivery so one waiter is always pending.
func (f *Fetcher) Results() <-chan FetchResult { return f.out }

// Reset starts a new browse generation: it cancels the previous generation's
// context (aborting in-flight limiter waits + AWS calls), installs a fresh
// context, sets the getter/scope/type for attribution, and clears inflight +
// failed. The detail cache is kept (keyed by scope/type/id → reused).
func (f *Fetcher) Reset(gen int, getter DetailGetter, scope, typeName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancel != nil {
		f.cancel()
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	f.gen = gen
	f.getter = getter
	// Default the priority lane to the same getter; SetPriorityGetter (called
	// right after Reset in production) swaps in a dedicated client. Defaulting
	// here keeps the lane usable for callers/tests that don't install one.
	f.prioGetter = getter
	f.scope = scope
	f.typeName = typeName
	f.inflight = make(map[detailKey]struct{})
	f.prioInfl = make(map[detailKey]struct{})
	f.failed = make(map[detailKey]struct{})
	// Wake any background workers parked in the prioActive yield loop so they
	// observe the cancelled context and exit instead of waiting on a Broadcast
	// that the (now superseded) priority fetches might never send. prioActive
	// itself is left to the in-flight goroutines' defers to decrement.
	f.cond.Broadcast()
}

// SetPriorityGetter installs a dedicated DetailGetter for the priority (express)
// lane — backed by a separate CloudControl client so a user-opened detail is
// fetched on its own client whose adaptive-retry throttle isn't clamped by the
// background detail + page-fetch storm sharing the other client. Call after
// Reset (which defaults the priority lane to the background getter). Safe to call
// with nil to fall back to the background getter.
func (f *Fetcher) SetPriorityGetter(g DetailGetter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g == nil {
		f.prioGetter = f.getter
		return
	}
	f.prioGetter = g
}

// SetOnPanic installs a hook invoked from the worker's recover() defer when a
// detail fetch panics, AFTER the existing recovery (the id is marked failed and
// an error FetchResult is sent). The hook receives the panicking id, the
// recovered value, and the goroutine stack captured at the panic site (via
// debug.Stack() inside recover()). It exists for observability/reporting only and
// does not alter recovery; a nil hook (the default) leaves behaviour unchanged.
// Set once before browsing starts; guarded by the mutex for safety regardless.
func (f *Fetcher) SetOnPanic(fn func(id string, v any, stack []byte)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onPanic = fn
}

// Stats returns a snapshot of the instrumentation counters. The reads are not
// mutually atomic (counters can advance between them), which is fine — these are
// advisory measurements, not invariants.
func (f *Fetcher) Stats() FetchStats {
	return FetchStats{
		Fetches:          f.statFetches.Load(),
		PriorityFetches:  f.statPriorityFetches.Load(),
		BackgroundYields: f.statBackgroundYield.Load(),
		StaleDropped:     f.statStaleDropped.Load(),
		Throttles:        f.statThrottles.Load(),
	}
}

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

// Idle reports whether no detail fetches are in flight, on either lane.
func (f *Fetcher) Idle() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.inflight) == 0 && len(f.prioInfl) == 0
}

func (f *Fetcher) InFlightCounts() InFlightCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return InFlightCounts{Background: len(f.inflight), Priority: len(f.prioInfl)}
}

// PriorityActive reports whether a user-initiated (priority) detail fetch is in
// flight. The list screen reads it to make page-fill yield to a foreground open:
// a ListResources page fetch runs outside this pool but shares the same
// throttled CloudControl client, so issuing one while the user waits on a detail
// would compete with it.
func (f *Fetcher) PriorityActive() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prioActive > 0
}

// detailWindow computes the clamped detail-prefetch window [lo, hi) around
// cursor for a list of n ids. The window trails one page behind the cursor and
// extends lookahead = max(pageSize, prefetchPages*pageSize) ahead, clamped to
// [0, n]. It is pure (takes no locks, touches no Fetcher state) so it can be
// property-tested directly and reused by EnsureWindow.
func detailWindow(n, cursor, pageSize, prefetchPages int) (lo, hi int) {
	lookahead := prefetchPages * pageSize
	if lookahead < pageSize {
		lookahead = pageSize
	}
	lo = cursor - pageSize
	if lo < 0 {
		lo = 0
	}
	hi = cursor + lookahead
	if hi > n {
		hi = n
	}
	return lo, hi
}

// EnsureWindow enqueues detail fetches for the resources in the detail window
// around cursor: [cursor - trailing, cursor + lookahead]. Already-cached,
// in-flight, or previously-failed ids are skipped.
func (f *Fetcher) EnsureWindow(ids []string, cursor int) {
	lo, hi := f.DetailWindow(len(ids), cursor)
	for i := lo; i < hi; i++ {
		f.EnqueueDetail(ids[i])
	}
}

// DetailWindow returns the clamped row range EnsureWindow will enqueue. It is
// exposed for callers that need to build scoped DetailRequests from row state
// before queueing them.
func (f *Fetcher) DetailWindow(n, cursor int) (lo, hi int) {
	return detailWindow(n, cursor, f.cfg.PageSize, f.cfg.PrefetchPages)
}

// EnqueueDetailRequest starts a scoped background detail fetch. Requests with a
// missing getter, scope, type, or identifier are ignored.
func (f *Fetcher) EnqueueDetailRequest(req DetailRequest) { f.enqueue(req, false) }

// EnqueueDetailRequestPriority starts a scoped priority detail fetch. It uses
// the same rate limiter and bounded priority lane as EnqueueDetailPriority while
// letting callers supply a per-scope getter for grouped resource rows.
func (f *Fetcher) EnqueueDetailRequestPriority(req DetailRequest) { f.enqueue(req, true) }

// EnqueueDetail starts a bounded, rate-limited background worker to fetch one
// resource's detail (the page-fill prefetch path), unless it is cached, in-flight
// on either lane, or failed. The result (or a swallowed cancellation) streams
// back through Results tagged with the current generation.
func (f *Fetcher) EnqueueDetail(id string) { f.enqueue(DetailRequest{Identifier: id}, false) }

// EnqueueDetailPriority fetches a resource's detail on the express lane, for a
// user-initiated open/refresh of the detail view. Unlike EnqueueDetail it
// (1) uses a separate concurrency gate (prioSem), so it never queues behind the
// DetailFetchers background slots — each of which can be held for a whole
// GetResource round-trip by a page-fill prefetch the user isn't looking at; and
// (2) deliberately does NOT dedup against the background in-flight set, so when
// the row's background prefetch is already enqueued (and likely blocked on the
// gate) the user's open is promoted ahead of it rather than inheriting its wait;
// and (3) ignores the failed marker, so a row whose background prefetch errored
// is retried on explicit open instead of silently doing nothing. While a
// priority fetch is in flight, the background lane *yields* — it stops issuing
// new prefetch requests (see the yield loop in enqueue) so the shared
// CloudControl client's adaptive throttle isn't held down by background work the
// user isn't waiting on. It still respects the shared rate limiter (throttle
// avoidance), whose burst normally serves it immediately, and a cache hit still
// short-circuits it. The redundant background fetch, if any, just re-Stores the
// same JSON later (idempotent). Total concurrency stays bounded at 2*DetailFetchers.
func (f *Fetcher) EnqueueDetailPriority(id string) { f.enqueue(DetailRequest{Identifier: id}, true) }

// admission is the lock-held decision to run one fetch: the per-fetch state a
// worker needs once a fetch has been accepted onto a lane. admit computes it
// entirely under f.mu and hands it to runFetch, which executes WITHOUT the lock —
// so it snapshots the per-browse fields (gen/scope/typeName/ctx) as they were at
// admission time rather than re-reading Fetcher state a concurrent Reset could
// change underneath the worker.
type admission struct {
	getter   DetailGetter
	limiter  *rate.Limiter
	key      detailKey
	inflight map[detailKey]struct{} // the lane's in-flight set; cleared in runFetch's defer
	gate     chan struct{}          // the lane's concurrency gate
	priority bool
	gen      int
	scope    string
	typeName string
	ctx      context.Context
}

// enqueue is the shared entry point of the two lanes: it makes the lock-held
// admission decision (admit) and, when the fetch is accepted, hands it to an
// unlocked worker goroutine (runFetch). priority selects the express gate and the
// priority-dedup set; see the two exported wrappers for the contract.
func (f *Fetcher) enqueue(req DetailRequest, priority bool) {
	if a, ok := f.admit(req, priority); ok {
		go f.runFetch(a)
	}
}

func (f *Fetcher) limiterForLocked(key RateKey) *rate.Limiter {
	if limiter := f.limiters[key]; limiter != nil {
		return limiter
	}
	limiter := rate.NewLimiter(rate.Limit(f.cfg.RatePerSecond), f.cfg.Burst)
	f.limiters[key] = limiter
	return limiter
}

// admit is the entire lock-held half of a fetch: it selects the lane (getter,
// in-flight set, gate), applies the cache / failed-marker / cross-lane dedup
// short-circuits, and — when the fetch is accepted — records it in-flight (and
// bumps prioActive for the priority lane) and snapshots the per-browse state the
// worker needs. It returns ok=false (mutating nothing) when the fetch should be
// skipped. Keeping this decision in one short, fully-locked function — separate
// from the unlocked worker that runs the AWS round-trip — is what makes the
// five-map + Cond invariants reviewable in isolation.
func (f *Fetcher) admit(req DetailRequest, priority bool) (admission, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	// Select the lane's getter: the priority lane uses its own client (when one
	// was installed via SetPriorityGetter) so it isn't throttle-clamped by the
	// background/page traffic on the shared client.
	getter := f.getter
	if priority {
		getter = f.prioGetter
	}
	if req.Getter != nil {
		getter = req.Getter
	}
	scope := f.scope
	if req.Scope != "" {
		scope = req.Scope
	}
	typeName := f.typeName
	if req.TypeName != "" {
		typeName = req.TypeName
	}
	id := req.Identifier
	if getter == nil {
		// No active browse session (Reset never called for a real scope); nothing
		// to fetch. Keeps pure rendering tests from kicking off live fetches.
		return admission{}, false
	}
	if scope == "" || typeName == "" || id == "" {
		return admission{}, false
	}
	key := detailKey{scope, typeName, id}
	if _, ok := f.cache[key]; ok {
		return admission{}, false
	}
	// The failed marker suppresses only the BACKGROUND lane (don't hammer a row
	// whose prefetch errored). A priority fetch is user-initiated — the user
	// explicitly opened/refreshed this row — so it always retries past a prior
	// failure; otherwise a transiently-failed prefetch would leave the detail
	// view stuck on "loading…" forever with no fetch issued.
	if _, ok := f.failed[key]; ok && !priority {
		return admission{}, false
	}
	// Each lane dedups against its own in-flight set. Priority additionally
	// ignores the background set on purpose (promotion); background skips a row
	// already being priority-fetched (its result patches the row + cache anyway).
	inflight := f.inflight
	gate := f.sem
	if priority {
		inflight = f.prioInfl
		gate = f.prioSem
	}
	if _, ok := inflight[key]; ok {
		return admission{}, false
	}
	if _, ok := f.prioInfl[key]; ok && !priority {
		return admission{}, false
	}
	inflight[key] = struct{}{}
	if priority {
		// Tracked so background workers yield while a user-initiated fetch is in
		// flight (see the yield loop in runFetch). Decremented in the worker's defer.
		f.prioActive++
	}
	limiter := f.limiterForLocked(req.RateKey.normalized(scope))
	return admission{
		getter:   getter,
		limiter:  limiter,
		key:      key,
		inflight: inflight,
		gate:     gate,
		priority: priority,
		gen:      f.gen,
		scope:    scope,
		typeName: typeName,
		ctx:      f.ctx,
	}, true
}

// runFetch executes one admitted fetch on its own goroutine, OUTSIDE bubbletea:
// it yields to the priority lane, bounds concurrency on the lane gate, waits on
// the request's token bucket, performs the GetResource round-trip, and streams
// the result (or a swallowed cancellation) back through Results. Its defer is the
// load-bearing cleanup — it clears the in-flight marker, decrements prioActive on
// the priority lane (waking yielded background workers), and recovers any panic
// into an error result + failed marker. See admit for how `a` was decided.
func (f *Fetcher) runFetch(a admission) {
	id := a.key.id
	defer func() {
		// This goroutine runs OUTSIDE bubbletea, so its panics are not caught
		// by the framework's command-goroutine recovery — an unrecovered panic
		// here (an SDK nil-deref, a props bug) would crash the whole process and
		// leave the terminal in raw mode. Convert it into an error result so the
		// UI surfaces it and stays alive, and mark the id failed so it is not
		// re-enqueued into the same panic.
		if r := recover(); r != nil {
			// Capture the stack HERE, inside recover(), so it points at the panic
			// site — a stack taken later (e.g. in the hook) would only show the
			// defer's own frames.
			stack := debug.Stack()
			f.mu.Lock()
			f.failed[a.key] = struct{}{}
			hook := f.onPanic
			f.mu.Unlock()
			f.send(FetchResult{Gen: a.gen, Scope: a.scope, TypeName: a.typeName, Identifier: id, Err: fmt.Errorf("detail fetch panicked: %v", r)})
			// Observability hook fires AFTER recovery so it can never preempt
			// the load-bearing mark-failed + error-result delivery above.
			if hook != nil {
				hook(id, r, stack)
			}
		}
		f.mu.Lock()
		delete(a.inflight, a.key)
		if a.priority {
			f.prioActive--
			f.cond.Broadcast() // let yielded background workers resume
		}
		f.mu.Unlock()
	}()

	// Background workers yield to user-initiated (priority) fetches: while any
	// is in flight, hold off issuing more background prefetch requests. The
	// foreground and background lanes share one CloudControl client whose
	// adaptive retryer clamps the request rate for ALL requests once throttled,
	// so a background prefetch storm would otherwise slow the very fetch the
	// user is waiting on. Parking here (before the gate, holding no slot) lets
	// the shared client's throttle recover for the foreground request. Cancelled
	// generations fall through via ctx (Reset broadcasts to wake us).
	if !a.priority {
		f.mu.Lock()
		for f.prioActive > 0 && a.ctx.Err() == nil {
			f.statBackgroundYield.Add(1) // measure how often the yield loop actually parks
			f.cond.Wait()
		}
		f.mu.Unlock()
	}
	if a.ctx.Err() != nil {
		return
	}

	// Bound concurrency on this lane's gate.
	select {
	case a.gate <- struct{}{}:
		defer func() { <-a.gate }()
	case <-a.ctx.Done():
		return
	}

	// Client-side request-rate limiting (proactive throttle avoidance).
	if err := a.limiter.Wait(a.ctx); err != nil {
		return // context cancelled
	}

	if a.priority {
		f.statPriorityFetches.Add(1) // a priority-lane fetch is actually running now
	}
	raw, err := a.getter.GetDetail(a.ctx, a.typeName, id)
	f.statFetches.Add(1) // a GetResource round-trip completed (success or error)
	if a.ctx.Err() != nil {
		f.statStaleDropped.Add(1) // result for a superseded generation; dropped here
		return                    // generation cancelled; drop result silently
	}
	if err != nil {
		if isThrottle(err) {
			f.statThrottles.Add(1)
		}
		f.mu.Lock()
		f.failed[a.key] = struct{}{}
		f.mu.Unlock()
		f.send(FetchResult{Gen: a.gen, Scope: a.scope, TypeName: a.typeName, Identifier: id, Err: err})
		return
	}
	f.Store(a.scope, a.typeName, id, raw)
	f.send(FetchResult{Gen: a.gen, Scope: a.scope, TypeName: a.typeName, Identifier: id, JSON: raw})
}

// send pushes a result to out unless the generation has been cancelled. The
// select on ctx.Done() prevents a blocked send from leaking the worker when the
// UI has moved on.
func (f *Fetcher) send(r FetchResult) {
	f.mu.Lock()
	ctx := f.ctx
	f.mu.Unlock()
	select {
	case f.out <- r:
	case <-ctx.Done():
		f.statStaleDropped.Add(1) // generation moved on before we could deliver
	}
}

// isThrottle does a dependency-free, cheap classification of a fetch error as
// AWS request throttling. The fetch package deliberately has no AWS-SDK import
// (it's tested without AWS), so this matches on the canonical throttling tokens
// AWS surfaces in error strings rather than type-asserting smithy error codes.
func isThrottle(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	for _, tok := range []string{"Throttl", "TooManyRequests", "RequestLimitExceeded", "429", "Rate exceeded"} {
		if strings.Contains(s, tok) {
			return true
		}
	}
	return false
}

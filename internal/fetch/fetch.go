// Package fetch owns the bounded, rate-limited detail-fetch worker pool that
// streams CloudControl GetResource results back to the UI. It has no dependency
// on bubbletea or the model: results are delivered over an exported channel
// (Results) and the UI layer adapts them into its own message type. The seam
// the pool calls through is DetailGetter, which the AWS layer implements.
//
// Source layout: this file owns the types and the Fetcher lifecycle
// (construction, Reset, lane getters). The worker pipeline lives in pool.go,
// rate-bucket selection in ratekey.go, the detail cache in cache.go, the
// prefetch window math in window.go, and advisory status reads in stats.go.
package fetch

import (
	"context"
	"sync"
	"sync/atomic"

	"golang.org/x/time/rate"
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

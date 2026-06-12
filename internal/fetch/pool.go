package fetch

// This file owns the worker pipeline: the enqueue entry points, the lock-held
// admission decision, the unlocked worker that runs the AWS round-trip, and
// result delivery. The two-lane semantics (background page-fill vs priority
// user-opens) live entirely here.

import (
	"context"
	"fmt"
	"runtime/debug"
	"strings"

	"golang.org/x/time/rate"
)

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
// priority-dedup set; see the four exported wrappers for the contract.
func (f *Fetcher) enqueue(req DetailRequest, priority bool) {
	if a, ok := f.admit(req, priority); ok {
		go f.runFetch(a)
	}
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
	// finish clears the in-flight marker (and the priority-lane accounting)
	// exactly once. Every result-delivery path calls it BEFORE f.send: a
	// consumer that reacts to a result by invalidating and re-enqueueing the
	// same id (a detail refresh) would otherwise race the worker's cleanup —
	// if the re-enqueue wins, admit still sees the stale in-flight marker and
	// silently swallows the fetch, leaving the caller waiting forever.
	finished := false
	finish := func() {
		f.mu.Lock()
		if !finished {
			finished = true
			delete(a.inflight, a.key)
			if a.priority {
				f.prioActive--
				f.cond.Broadcast() // let yielded background workers resume
			}
		}
		f.mu.Unlock()
	}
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
			finish()
			f.send(FetchResult{Gen: a.gen, Scope: a.scope, TypeName: a.typeName, Identifier: id, Err: fmt.Errorf("detail fetch panicked: %v", r)})
			// Observability hook fires AFTER recovery so it can never preempt
			// the load-bearing mark-failed + error-result delivery above.
			if hook != nil {
				hook(id, r, stack)
			}
		}
		finish() // no-op when a delivery path already ran it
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
		finish()
		f.send(FetchResult{Gen: a.gen, Scope: a.scope, TypeName: a.typeName, Identifier: id, Err: err})
		return
	}
	f.Store(a.scope, a.typeName, id, raw)
	finish()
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

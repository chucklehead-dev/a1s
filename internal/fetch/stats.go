package fetch

// This file owns the advisory status reads: instrumentation counters and
// in-flight/idle state the UI polls for spinners and diagnostics.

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

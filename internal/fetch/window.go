package fetch

// This file owns the detail-prefetch window math: which rows around the
// cursor get background detail fetches.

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

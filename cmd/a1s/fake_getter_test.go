package main

import (
	"context"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"testing"
	"time"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// fakeGetter is a minimal fetch.DetailGetter for the model-coupled tests
// (list_detail_test, screen_columns_test). When release is non-nil and never
// closed, GetDetail blocks forever, so background detail fetches never complete
// and the test drives the cache directly via Fetcher.Store for deterministic
// control. The pool/limiter/cancel behaviour is tested separately in
// internal/fetch with its own richer fake.
type fakeGetter struct {
	release chan struct{}
}

func newFakeGetter() *fakeGetter { return &fakeGetter{} }

func (g *fakeGetter) GetDetail(ctx context.Context, typeName, id string) (string, error) {
	if g.release != nil {
		select {
		case <-g.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "", nil
}

// drain reads n streamed results from the fetcher and adapts them into the UI's
// resourceDetailReadyMsg, so a test can feed them back through step(). Fails on
// timeout.
func drain(t *testing.T, f *fetch.Fetcher, n int) []resourceDetailReadyMsg {
	t.Helper()
	out := make([]resourceDetailReadyMsg, 0, n)
	for i := 0; i < n; i++ {
		select {
		case r := <-f.Results():
			out = append(out, browse.DetailResultToMsg(r))
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for result %d/%d", i+1, n)
		}
	}
	return out
}

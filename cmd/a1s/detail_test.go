package main

import (
	"errors"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// TestDetailResultToMsg pins the FetchResult -> resourceDetailReadyMsg field
// mapping that both waitForDetail and the drain() test helper route through, so
// gen/identifier/json/err stay wired correctly (and a new field can't silently
// drop on one side of a hand-copied conversion).
func TestDetailResultToMsg(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		got := detailResultToMsg(fetch.FetchResult{
			Gen: 7, Identifier: "res-1", JSON: `{"Arn":"a"}`,
		})
		want := resourceDetailReadyMsg{stamp: browseStamp{gen: 7}, identifier: "res-1", json: `{"Arn":"a"}`}
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("error preserves gen+identifier and carries err", func(t *testing.T) {
		boom := errors.New("get resource failed")
		got := detailResultToMsg(fetch.FetchResult{Gen: 3, Identifier: "res-2", Err: boom})
		if got.stamp.gen != 3 || got.identifier != "res-2" {
			t.Errorf("attribution lost: gen=%d id=%q", got.stamp.gen, got.identifier)
		}
		if got.err != boom {
			t.Errorf("err = %v, want the original error", got.err)
		}
		if got.json != "" {
			t.Errorf("json = %q, want empty on error", got.json)
		}
	})
}

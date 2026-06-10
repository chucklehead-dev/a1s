package browse

import (
	"errors"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// TestDetailResultToMsg pins the FetchResult -> DetailReadyMsg field mapping
// that both WaitForDetail and test drain helpers route through, so
// gen/identifier/json/err stay wired correctly (and a new field can't silently
// drop on one side of a hand-copied conversion).
func TestDetailResultToMsg(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		got := DetailResultToMsg(fetch.FetchResult{
			Gen: 7, Identifier: "res-1", JSON: `{"Arn":"a"}`,
		})
		want := DetailReadyMsg{Stamp: Stamp{Gen: 7}, Identifier: "res-1", JSON: `{"Arn":"a"}`}
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("error preserves gen+identifier and carries err", func(t *testing.T) {
		boom := errors.New("get resource failed")
		got := DetailResultToMsg(fetch.FetchResult{Gen: 3, Identifier: "res-2", Err: boom})
		if got.Stamp.Gen != 3 || got.Identifier != "res-2" {
			t.Errorf("attribution lost: gen=%d id=%q", got.Stamp.Gen, got.Identifier)
		}
		if got.Err != boom {
			t.Errorf("Err = %v, want the original error", got.Err)
		}
		if got.JSON != "" {
			t.Errorf("JSON = %q, want empty on error", got.JSON)
		}
	})
}

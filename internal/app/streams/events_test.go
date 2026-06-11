package streams

import (
	"context"
	"testing"
	"time"
)

func TestWindowEnding(t *testing.T) {
	end := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	w := WindowEnding(end, time.Hour)
	if w.End != end {
		t.Fatalf("End = %v, want %v", w.End, end)
	}
	if want := end.Add(-time.Hour); w.Start != want {
		t.Fatalf("Start = %v, want %v", w.Start, want)
	}
}

func TestClampPreset(t *testing.T) {
	if got := ClampPreset(-1); got != 0 {
		t.Errorf("ClampPreset(-1) = %d, want 0", got)
	}
	if got := ClampPreset(len(WindowPresets)); got != len(WindowPresets)-1 {
		t.Errorf("ClampPreset(max) = %d, want %d", got, len(WindowPresets)-1)
	}
	if got := ClampPreset(2); got != 2 {
		t.Errorf("ClampPreset(2) = %d, want 2", got)
	}
}

func TestPresetLabels(t *testing.T) {
	cases := map[time.Duration]string{
		15 * time.Minute:    "15m",
		time.Hour:           "1h",
		6 * time.Hour:       "6h",
		24 * time.Hour:      "1d",
		7 * 24 * time.Hour:  "7d",
		90 * 24 * time.Hour: "90d",
	}
	for d, want := range cases {
		if got := PresetLabel(d); got != want {
			t.Errorf("PresetLabel(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestDefaultPresetsAreValidIndexes(t *testing.T) {
	for _, i := range []int{DefaultLogsPreset, DefaultTrailPreset} {
		if i < 0 || i >= len(WindowPresets) {
			t.Fatalf("default preset %d outside WindowPresets", i)
		}
	}
}

func TestMergeEventsDedupesAndSortsOldestFirst(t *testing.T) {
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	existing := []StreamEvent{
		{ID: "b", Timestamp: t0.Add(2 * time.Minute), Summary: "two"},
		{ID: "a", Timestamp: t0.Add(1 * time.Minute), Summary: "one"},
	}
	batch := []StreamEvent{
		{ID: "b", Timestamp: t0.Add(2 * time.Minute), Summary: "two-dup"},
		{ID: "c", Timestamp: t0.Add(3 * time.Minute), Summary: "three"},
		{ID: "d", Timestamp: t0, Summary: "zero"},
	}
	got := MergeEvents(existing, batch)
	if len(got) != 4 {
		t.Fatalf("merged %d events, want 4 (duplicate id dropped)", len(got))
	}
	wantOrder := []string{"zero", "one", "two", "three"}
	for i, want := range wantOrder {
		if got[i].Summary != want {
			t.Errorf("merged[%d] = %q, want %q", i, got[i].Summary, want)
		}
	}
}

func TestMergeEventsTimestampTieBreaksOnID(t *testing.T) {
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	got := MergeEvents(nil, []StreamEvent{
		{ID: "z", Timestamp: t0},
		{ID: "a", Timestamp: t0},
	})
	if got[0].ID != "a" || got[1].ID != "z" {
		t.Fatalf("tie-break order = %q,%q, want a,z", got[0].ID, got[1].ID)
	}
}

func TestSummaryHead(t *testing.T) {
	if got := SummaryHead("first line\nsecond"); got != "first line" {
		t.Errorf("SummaryHead = %q", got)
	}
	if got := SummaryHead("single"); got != "single" {
		t.Errorf("SummaryHead = %q", got)
	}
}

func TestNextFollowDelayBacksOffEmptyPollsAndResetsOnNews(t *testing.T) {
	d := NextFollowDelay(0, false)
	if d != FollowBaseDelay {
		t.Fatalf("first delay = %v, want base %v", d, FollowBaseDelay)
	}
	// Empty polls double up to the cap.
	for i := 0; i < 10; i++ {
		next := NextFollowDelay(d, false)
		if next < d {
			t.Fatalf("delay shrank without news: %v -> %v", d, next)
		}
		d = next
	}
	if d != FollowMaxDelay {
		t.Fatalf("backoff cap = %v, want %v", d, FollowMaxDelay)
	}
	// New events snap back to base.
	if got := NextFollowDelay(d, true); got != FollowBaseDelay {
		t.Fatalf("delay after news = %v, want base %v", got, FollowBaseDelay)
	}
}

// compositeStub pages one canned batch per Fetch with optional sub-cursors.
type compositeStub struct {
	pages  [][]StreamEvent
	caught []Cursor
}

func (s *compositeStub) CanFollow() bool { return false }
func (s *compositeStub) Fetch(_ context.Context, _ Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	s.caught = append(s.caught, cursor)
	idx := 0
	if cursor != nil {
		idx = len(s.caught) - 1 // sequential paging; cursor content checked below
	}
	if idx >= len(s.pages) {
		return nil, nil, nil
	}
	if idx+1 < len(s.pages) {
		token := "p" + string(rune('0'+idx+1))
		return s.pages[idx], Cursor(&token), nil
	}
	return s.pages[idx], nil, nil
}

func TestCompositeSourceChainsSourcesThroughOneCursor(t *testing.T) {
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	east := &compositeStub{pages: [][]StreamEvent{
		{{ID: "e1", Timestamp: t0.Add(3 * time.Minute), Summary: "east-1"}},
		{{ID: "e2", Timestamp: t0.Add(1 * time.Minute), Summary: "east-2"}},
	}}
	west := &compositeStub{pages: [][]StreamEvent{
		{{ID: "w1", Timestamp: t0.Add(2 * time.Minute), Summary: "west-1"}},
	}}
	src := CompositeSource{Sources: []Source{east, west}}
	if src.CanFollow() {
		t.Fatal("composite trail source must be poll-only")
	}

	window := WindowEnding(t0.Add(time.Hour), time.Hour)
	var all []StreamEvent
	var cursor Cursor
	fetches := 0
	for {
		fetches++
		if fetches > 10 {
			t.Fatal("composite cursor did not terminate")
		}
		batch, next, err := src.Fetch(context.Background(), window, cursor)
		if err != nil {
			t.Fatal(err)
		}
		all = MergeEvents(all, batch)
		if next == nil {
			break
		}
		cursor = next
	}
	if len(east.caught) != 2 || len(west.caught) != 1 {
		t.Fatalf("fetch fan: east=%d west=%d, want full paging of east then west", len(east.caught), len(west.caught))
	}
	wantOrder := []string{"east-2", "west-1", "east-1"}
	if len(all) != len(wantOrder) {
		t.Fatalf("merged %d events, want %d", len(all), len(wantOrder))
	}
	for i, want := range wantOrder {
		if all[i].Summary != want {
			t.Errorf("merged[%d] = %q, want %q (timestamp interleave across regions)", i, all[i].Summary, want)
		}
	}
}

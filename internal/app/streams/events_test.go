package streams

import (
	"context"
	"slices"
	"sort"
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

// ---- MatchEventResources ----------------------------------------------------

func idIndex(ids ...string) map[string]int {
	m := make(map[string]int, len(ids))
	for i, id := range ids {
		m[id] = i
	}
	return m
}

func matchSorted(events []StreamEvent, typeName string, ids map[string]int) []string {
	result := MatchEventResources(events, typeName, ids)
	sort.Strings(result)
	return result
}

func TestMatchEventResourcesExactIdentifier(t *testing.T) {
	events := []StreamEvent{
		{Resources: []EventResource{{Type: "AWS::S3::Bucket", Name: "bucket-alpha"}}},
		{Resources: []EventResource{{Type: "AWS::S3::Bucket", Name: "bucket-beta"}}},
	}
	got := matchSorted(events, "AWS::S3::Bucket", idIndex("bucket-alpha", "bucket-gamma"))
	if want := []string{"bucket-alpha"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestMatchEventResourcesArnTailMatch(t *testing.T) {
	events := []StreamEvent{
		{Resources: []EventResource{
			{Type: "AWS::S3::Bucket", Name: "arn:aws:s3:::bucket-alpha"},
		}},
	}
	got := matchSorted(events, "AWS::S3::Bucket", idIndex("bucket-alpha", "bucket-beta"))
	if want := []string{"bucket-alpha"}; !slices.Equal(got, want) {
		t.Fatalf("ARN-tail: got %v, want %v", got, want)
	}
}

func TestMatchEventResourcesArnTailMatchWithPath(t *testing.T) {
	// IAM role ARN: the path segment must be stripped to expose the role name.
	events := []StreamEvent{
		{Resources: []EventResource{
			{Type: "AWS::IAM::Role", Name: "arn:aws:iam::123456789012:role/my-path/app-role"},
		}},
	}
	got := matchSorted(events, "AWS::IAM::Role", idIndex("app-role"))
	if want := []string{"app-role"}; !slices.Equal(got, want) {
		t.Fatalf("IAM path-role ARN-tail: got %v, want %v", got, want)
	}
}

func TestMatchEventResourcesCrossTypeIgnored(t *testing.T) {
	events := []StreamEvent{
		{Resources: []EventResource{{Type: "AWS::EC2::Instance", Name: "i-123"}}},
	}
	got := MatchEventResources(events, "AWS::S3::Bucket", idIndex("i-123"))
	if len(got) != 0 {
		t.Fatalf("cross-type event matched: got %v", got)
	}
}

func TestMatchEventResourcesEmptyTypeMatchesAny(t *testing.T) {
	// Some CloudTrail events omit the resource type; they should match by name.
	events := []StreamEvent{
		{Resources: []EventResource{{Type: "", Name: "bucket-alpha"}}},
	}
	got := matchSorted(events, "AWS::S3::Bucket", idIndex("bucket-alpha"))
	if want := []string{"bucket-alpha"}; !slices.Equal(got, want) {
		t.Fatalf("empty-type event: got %v, want %v", got, want)
	}
}

func TestMatchEventResourcesNoMatchReturnsNil(t *testing.T) {
	events := []StreamEvent{
		{Resources: []EventResource{{Type: "AWS::S3::Bucket", Name: "bucket-x"}}},
	}
	if got := MatchEventResources(events, "AWS::S3::Bucket", idIndex("bucket-alpha")); got != nil {
		t.Fatalf("want nil for no match, got %v", got)
	}
}

func TestMatchEventResourcesDeduplicates(t *testing.T) {
	events := []StreamEvent{
		{Resources: []EventResource{{Type: "AWS::S3::Bucket", Name: "bucket-alpha"}}},
		{Resources: []EventResource{{Type: "AWS::S3::Bucket", Name: "bucket-alpha"}}},
	}
	got := MatchEventResources(events, "AWS::S3::Bucket", idIndex("bucket-alpha"))
	if len(got) != 1 {
		t.Fatalf("want 1 deduplicated match, got %d: %v", len(got), got)
	}
}

func TestArnFinalSegmentEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{"bucket", "arn:aws:s3:::bucket-alpha", "bucket-alpha", true},
		{"role with path", "arn:aws:iam::123:role/path/name", "name", true},
		{"lambda", "arn:aws:lambda:us-east-1:123:function:my-func", "my-func", true},
		{"not arn", "i-12345", "", false},
		{"arn too short", "arn:aws:s3:::", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := arnFinalSegment(tc.in)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if got != tc.want {
				t.Fatalf("segment = %q, want %q", got, tc.want)
			}
		})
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

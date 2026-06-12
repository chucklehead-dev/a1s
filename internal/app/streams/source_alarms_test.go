package streams

// Alarm-history source tests run against the testworld SDK mock through the
// REAL generated cloudwatch client (the smithy-fidelity discipline), so the
// window mapping and token paging are exercised end to end.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func alarmsWorld(t *testing.T) (testworld.World, string) {
	t.Helper()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      3,
		Profile:   testworld.ProfileListBasic,
		CorpusDir: miniCorpusDir(t),
		Alarms:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	return world, server.URL
}

func alarmsSource(endpoint string, pageSize int) AlarmsSource {
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return AlarmsSource{
		Lister: awsclient.CWAlarmsClient{
			CW: cloudwatch.New(cloudwatch.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)}),
		},
		PageSize: pageSize,
	}
}

func TestAlarmsSourcePagesBoundedWindow(t *testing.T) {
	world, endpoint := alarmsWorld(t)
	wantTotal := 0
	for _, summaries := range world.Oracle.AlarmHistorySummaries {
		wantTotal += len(summaries)
	}
	if wantTotal == 0 {
		t.Fatal("alarm world seeded no history")
	}
	src := alarmsSource(endpoint, 3)
	if src.CanFollow() {
		t.Fatal("alarms source must not be followable (poll-only)")
	}

	window := WindowEnding(time.Now().UTC(), WindowPresets[DefaultTrailPreset])
	var all []StreamEvent
	var cursor Cursor
	pages := 0
	for {
		batch, next, err := src.Fetch(context.Background(), window, cursor)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		pages++
		all = MergeEvents(all, batch)
		if next == nil {
			break
		}
		cursor = next
	}
	if pages < 2 {
		t.Fatalf("page size 3 over %d items yielded %d page(s), want cursor chaining", wantTotal, pages)
	}
	if len(all) != wantTotal {
		t.Fatalf("fetched %d events, want %d", len(all), wantTotal)
	}

	// Per alarm, the summaries arrive in the oracle's chronological order
	// (MergeEvents sorts oldest first).
	byAlarm := map[string][]string{}
	for i, e := range all {
		if e.Kind != KindAlarms {
			t.Errorf("event[%d] kind = %v, want alarms", i, e.Kind)
		}
		if e.Actor == "" || e.ID == "" || e.Timestamp.IsZero() {
			t.Errorf("event[%d] missing alarm name/id/timestamp: %+v", i, e)
		}
		if e.Detail == "" {
			t.Errorf("event[%d] missing the HistoryData document", i)
		}
		byAlarm[e.Actor] = append(byAlarm[e.Actor], e.Summary)
	}
	for alarm, want := range world.Oracle.AlarmHistorySummaries {
		got := byAlarm[alarm]
		if len(got) != len(want) {
			t.Fatalf("alarm %q: %d summaries, want %d", alarm, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("alarm %q summary[%d] = %q, want %q", alarm, i, got[i], want[i])
			}
		}
	}

	// A stale window (entirely before the fixtures) yields nothing.
	stale := WindowEnding(time.Now().UTC().Add(-48*time.Hour), time.Hour)
	batch, next, err := src.Fetch(context.Background(), stale, nil)
	if err != nil {
		t.Fatalf("Fetch (stale window): %v", err)
	}
	if len(batch) != 0 || next != nil {
		t.Fatalf("stale window returned %d events (next=%v), want none", len(batch), next)
	}
}

func TestAlarmsSourceDeduplicatesAcrossOverlappingReads(t *testing.T) {
	_, endpoint := alarmsWorld(t)
	src := alarmsSource(endpoint, 0)
	window := WindowEnding(time.Now().UTC(), WindowPresets[DefaultTrailPreset])
	first, _, err := src.Fetch(context.Background(), window, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	merged := MergeEvents(nil, first)
	// A re-read of the same window must merge idempotently: the synthetic
	// "<alarm>|<timestamp>" IDs are stable across reads.
	again, _, err := src.Fetch(context.Background(), window, nil)
	if err != nil {
		t.Fatalf("Fetch (again): %v", err)
	}
	if got := len(MergeEvents(merged, again)); got != len(merged) {
		t.Fatalf("overlapping re-read grew the merge: %d -> %d", len(merged), got)
	}
}

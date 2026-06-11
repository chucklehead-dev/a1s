package streams

// Source tests run against the testworld SDK mock through REAL generated
// clients (the smithy-fidelity discipline), so paging, window math, and
// rate-limiter behavior are exercised end to end without AWS.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func streamWorld(t *testing.T) (testworld.World, string) {
	t.Helper()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      3,
		Profile:   testworld.ProfileListBasic,
		CorpusDir: miniCorpusDir(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	return world, server.URL
}

// miniCorpusDir writes a single tiny schema so world generation never
// depends on the full cfn_schemas corpus being present.
func miniCorpusDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::Mock::Widget",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/Name"},
		"properties": map[string]any{
			"Name":    map[string]any{"type": "string"},
			"Arn":     map[string]any{"type": "string"},
			"Status":  map[string]any{"type": "string"},
			"Owner":   map[string]any{"type": "string"},
			"Created": map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__Mock__Widget_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLogsSourcePagesBoundedWindow(t *testing.T) {
	world, endpoint := streamWorld(t)
	if len(world.LogEvents) == 0 {
		t.Fatal("world has no log events")
	}
	group := world.LogEvents[0].LogGroup
	want := world.Oracle.LogMessagesByGroup[group]

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	src := LogsSource{
		Lister:   awsclient.CWLLogEventsLister{Logs: cloudwatchlogs.New(cloudwatchlogs.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})},
		Group:    group,
		PageSize: 3,
	}
	if !src.CanFollow() {
		t.Fatal("logs source must be followable")
	}

	window := WindowEnding(time.Now().UTC(), WindowPresets[DefaultLogsPreset])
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
		t.Fatalf("page size 3 over %d fixtures yielded %d page(s), want cursor chaining", len(want), pages)
	}
	if len(all) != len(want) {
		t.Fatalf("fetched %d events, want %d", len(all), len(want))
	}
	for i, e := range all {
		if e.Kind != KindLogs || e.Actor != "" {
			t.Errorf("event[%d] kind/actor = %v/%q, want logs row with empty actor", i, e.Kind, e.Actor)
		}
		if e.Summary != want[i] {
			t.Errorf("event[%d] summary = %q, want %q (oldest first)", i, e.Summary, want[i])
		}
		if e.Detail == "" || e.ID == "" || e.Timestamp.IsZero() {
			t.Errorf("event[%d] missing detail/id/timestamp: %+v", i, e)
		}
	}

	// A stale window (entirely before the fixtures) yields nothing.
	stale := WindowEnding(time.Now().UTC().Add(-2*time.Hour), time.Hour)
	batch, next, err := src.Fetch(context.Background(), stale, nil)
	if err != nil {
		t.Fatalf("Fetch (stale window): %v", err)
	}
	if len(batch) != 0 || next != nil {
		t.Fatalf("stale window returned %d events (next=%v), want none", len(batch), next)
	}
}

// recordingLimiter records Wait calls so rate-key plumbing is asserted
// without wall-clock sleeps.
type recordingLimiter struct {
	keys []fetch.RateKey
}

func (r *recordingLimiter) Wait(_ context.Context, key fetch.RateKey) error {
	r.keys = append(r.keys, key)
	return nil
}

func TestTrailSourceLooksUpByResourceAndWaitsOnLimiter(t *testing.T) {
	world, endpoint := streamWorld(t)
	if len(world.TrailEvents) == 0 {
		t.Fatal("world has no trail events")
	}
	resource := world.TrailEvents[0].Resources[0].Name
	wantNames := world.Oracle.TrailEventNamesByResource[resource]

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	limiter := &recordingLimiter{}
	key := fetch.RateKey{Credential: "mock-sdk", Region: "us-east-1"}
	src := TrailSource{
		Lister:       awsclient.CTTrailEventsLister{CT: cloudtrail.New(cloudtrail.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})},
		ResourceName: resource,
		Limiter:      limiter,
		RateKey:      key,
	}
	if src.CanFollow() {
		t.Fatal("trail source must not be followable (poll-only)")
	}

	window := WindowEnding(time.Now().UTC(), WindowPresets[DefaultTrailPreset])
	batch, next, err := src.Fetch(context.Background(), window, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if next != nil {
		t.Fatalf("unexpected continuation cursor for %d events", len(batch))
	}
	if len(limiter.keys) != 1 || limiter.keys[0] != key {
		t.Fatalf("limiter waits = %v, want exactly one wait on %v per Fetch", limiter.keys, key)
	}
	events := MergeEvents(nil, batch)
	if len(events) != len(wantNames) {
		t.Fatalf("fetched %d events for %q, want %d", len(events), resource, len(wantNames))
	}
	for i, e := range events {
		if e.Kind != KindTrail {
			t.Errorf("event[%d] kind = %v, want trail", i, e.Kind)
		}
		if e.Summary != wantNames[i] {
			t.Errorf("event[%d] summary = %q, want %q (merged oldest first)", i, e.Summary, wantNames[i])
		}
		if e.Actor != "mock-operator" {
			t.Errorf("event[%d] actor = %q, want mock-operator", i, e.Actor)
		}
		if len(e.Resources) == 0 || e.Resources[0].Name != resource {
			t.Errorf("event[%d] resources = %+v, want typed reference to %q", i, e.Resources, resource)
		}
		if !strings.Contains(e.Detail, e.Summary) {
			t.Errorf("event[%d] detail does not embed the raw CloudTrailEvent document", i)
		}
	}

	// Scope-wide mode (no resource filter) sees every region event and still
	// waits on the limiter once per page.
	wide := TrailSource{Lister: src.Lister, Limiter: limiter, RateKey: key, PageSize: 2}
	var all []StreamEvent
	var cursor Cursor
	for {
		page, nxt, err := wide.Fetch(context.Background(), window, cursor)
		if err != nil {
			t.Fatalf("Fetch (scope-wide): %v", err)
		}
		all = MergeEvents(all, page)
		if nxt == nil {
			break
		}
		cursor = nxt
	}
	if len(all) != len(world.TrailEvents) {
		t.Fatalf("scope-wide fetch saw %d events, want %d", len(all), len(world.TrailEvents))
	}
	wantWaits := 1 + (len(world.TrailEvents)+1)/2
	if len(limiter.keys) != wantWaits {
		t.Fatalf("limiter waits = %d, want %d (one per LookupEvents page)", len(limiter.keys), wantWaits)
	}
}

func TestLogsSourceAppliesServerSidePattern(t *testing.T) {
	world, endpoint := streamWorld(t)
	group := world.LogEvents[0].LogGroup
	all := world.Oracle.LogMessagesByGroup[group]
	if len(all) < 2 {
		t.Fatalf("want at least 2 fixture messages, got %d", len(all))
	}
	// Generated messages embed "event <n>"; "event 2" matches exactly one.
	const pattern = "event 2"

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	base := LogsSource{
		Lister: awsclient.CWLLogEventsLister{Logs: cloudwatchlogs.New(cloudwatchlogs.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})},
		Group:  group,
	}
	src := base.WithPattern(pattern)

	window := WindowEnding(time.Now().UTC(), WindowPresets[DefaultLogsPreset])
	events, next, err := src.Fetch(context.Background(), window, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if next != nil {
		t.Fatal("unexpected continuation cursor")
	}
	want := 0
	for _, msg := range all {
		if strings.Contains(msg, pattern) {
			want++
		}
	}
	if len(events) != want {
		t.Fatalf("pattern %q matched %d events, want %d (server-side filter)", pattern, len(events), want)
	}
	for _, e := range events {
		if !strings.Contains(e.Detail, pattern) {
			t.Errorf("event %q does not contain the pattern", e.Summary)
		}
	}
	// The derived source must not mutate the original.
	if base.Pattern != "" {
		t.Fatal("WithPattern mutated the receiver")
	}
}

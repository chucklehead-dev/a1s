package streams

// Stack-events source tests run against the testworld SDK mock through the
// REAL generated cloudformation client (the smithy-fidelity discipline), so
// paging and the client-side window math are exercised end to end. The
// world generates from a stack-only mini corpus, which also exercises the
// generator's self-guarding stack-event seeding.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// stackCorpusDir writes a minimal AWS::CloudFormation::Stack schema so the
// generated world carries stack rows (and therefore stack-event fixtures).
func stackCorpusDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::CloudFormation::Stack",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/StackName"},
		"properties": map[string]any{
			"StackName":   map[string]any{"type": "string"},
			"StackStatus": map[string]any{"type": "string"},
			"Description": map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__CloudFormation__Stack_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// stackEventsWorld generates a world with stack rows + seeded event
// histories and returns it with the first stack's name (sorted for
// determinism).
func stackEventsWorld(t *testing.T) (testworld.World, string) {
	t.Helper()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      5,
		Profile:   testworld.ProfileListBasic,
		CorpusDir: stackCorpusDir(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(world.Oracle.StackEventRowsByStack))
	for name := range world.Oracle.StackEventRowsByStack {
		names = append(names, name)
	}
	if len(names) == 0 {
		t.Fatal("generated world seeded no stack-event fixtures for its stack rows")
	}
	sort.Strings(names)
	return world, names[0]
}

func stackSource(endpoint, stackName string) StackEventsSource {
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return StackEventsSource{
		Lister: awsclient.CFNStackEventsLister{
			CFN: cloudformation.New(cloudformation.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)}),
		},
		StackName: stackName,
	}
}

func serveWorld(t *testing.T, world testworld.World) string {
	t.Helper()
	server := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	return server.URL
}

func TestStackEventsSourceWindowsAndMapsRows(t *testing.T) {
	world, stackName := stackEventsWorld(t)
	want := world.Oracle.StackEventRowsByStack[stackName]
	endpoint := serveWorld(t, world)
	src := stackSource(endpoint, stackName)
	if src.CanFollow() {
		t.Fatal("stack-events source must not be followable (poll-only)")
	}

	window := WindowEnding(time.Now().UTC(), WindowPresets[DefaultTrailPreset])
	var all []StreamEvent
	var cursor Cursor
	for {
		batch, next, err := src.Fetch(context.Background(), window, cursor)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		all = MergeEvents(all, batch)
		if next == nil {
			break
		}
		cursor = next
	}
	if len(all) != len(want) {
		t.Fatalf("fetched %d events, want %d", len(all), len(want))
	}
	for i, e := range all {
		if e.Kind != KindStack {
			t.Errorf("event[%d] kind = %v, want stack", i, e.Kind)
		}
		// Oracle rows are chronological "logicalId/STATUS"; MergeEvents
		// sorts oldest first, so they line up index for index.
		if got := e.Actor + "/" + e.Summary; got != want[i] {
			t.Errorf("event[%d] = %q, want %q", i, got, want[i])
		}
		if e.ID == "" || e.Timestamp.IsZero() {
			t.Errorf("event[%d] missing id/timestamp: %+v", i, e)
		}
		if !strings.Contains(e.Detail, e.Actor) || !strings.Contains(e.Detail, e.Summary) {
			t.Errorf("event[%d] detail does not embed the event document", i)
		}
	}
	// The seeded stack-level CREATE_IN_PROGRESS carries its reason in
	// Detail only (the peek field), never in the Summary cell.
	first := all[0]
	if !strings.Contains(first.Detail, "User Initiated") {
		t.Errorf("oldest event detail %q missing the status reason", first.Detail)
	}
	if strings.Contains(first.Summary, "User Initiated") {
		t.Error("status reason leaked into the Summary cell")
	}

	// A stale window (entirely before the fixtures) yields nothing and stops
	// the cursor chain client-side (DescribeStackEvents has no window params).
	stale := WindowEnding(time.Now().UTC().Add(-48*time.Hour), time.Hour)
	batch, next, err := src.Fetch(context.Background(), stale, nil)
	if err != nil {
		t.Fatalf("Fetch (stale window): %v", err)
	}
	if len(batch) != 0 || next != nil {
		t.Fatalf("stale window returned %d events (next=%v), want none and no cursor", len(batch), next)
	}
}

func TestStackEventsSourcePagesViaCursor(t *testing.T) {
	world, stackName := stackEventsWorld(t)
	seeded := len(world.Oracle.StackEventRowsByStack[stackName])
	// Pad past one mock page (50) so the NextToken chain is real.
	base := time.Now().UTC()
	const pad = 60
	for i := 0; i < pad; i++ {
		world.StackEvents = append(world.StackEvents, testworld.StackEventFixture{
			Region:            world.Regions[0],
			StackName:         stackName,
			EventID:           "pad-" + string(rune('a'+i/26)) + string(rune('a'+i%26)),
			LogicalResourceID: "PadResource",
			ResourceType:      "AWS::S3::Bucket",
			ResourceStatus:    "UPDATE_COMPLETE",
			Timestamp:         base.Add(-time.Duration(i+30) * time.Minute).UnixMilli(),
		})
	}
	endpoint := serveWorld(t, world)
	src := stackSource(endpoint, stackName)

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
		t.Fatalf("%d fixtures yielded %d page(s), want cursor chaining", seeded+pad, pages)
	}
	if len(all) != seeded+pad {
		t.Fatalf("fetched %d events, want %d", len(all), seeded+pad)
	}
}

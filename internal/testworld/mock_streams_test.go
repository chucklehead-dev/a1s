package testworld

// Smithy-fidelity round-trips for the event-stream operations: the REAL
// generated cloudwatchlogs and cloudtrail clients drive the mock, so the
// generated awsJson1.1 deserializers prove the wire shapes (key casing,
// epoch-milli vs epoch-second timestamps) match the smithy models.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	cttypes "github.com/aws/aws-sdk-go-v2/service/cloudtrail/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
)

func TestMockServerModelsFilterLogEvents(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 3, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(world.LogEvents) == 0 {
		t.Fatal("list-basic world generated no log events")
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := cloudwatchlogs.New(cloudwatchlogs.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	group := world.LogEvents[0].LogGroup
	want := world.Oracle.LogMessagesByGroup[group]
	if len(want) == 0 {
		t.Fatalf("oracle has no log messages for group %q", group)
	}

	// Paged read over the full window: limit 3 forces a continuation token.
	var got []string
	var token *string
	pages := 0
	for {
		out, err := client.FilterLogEvents(ctx, &cloudwatchlogs.FilterLogEventsInput{
			LogGroupName: aws.String(group),
			StartTime:    aws.Int64(time.Now().Add(-time.Hour).UnixMilli()),
			EndTime:      aws.Int64(time.Now().Add(time.Minute).UnixMilli()),
			Limit:        aws.Int32(3),
			NextToken:    token,
		})
		if err != nil {
			t.Fatalf("FilterLogEvents: %v", err)
		}
		pages++
		for _, e := range out.Events {
			if aws.ToInt64(e.Timestamp) == 0 || aws.ToString(e.LogStreamName) == "" || aws.ToString(e.EventId) == "" {
				t.Fatalf("event missing fields: %#v", e)
			}
			got = append(got, aws.ToString(e.Message))
		}
		if out.NextToken == nil {
			break
		}
		token = out.NextToken
	}
	if pages < 2 {
		t.Fatalf("expected token-chained pages with limit 3, got %d page(s)", pages)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("message[%d] = %q, want %q (events must arrive oldest first)", i, got[i], want[i])
		}
	}

	// A window that ends before every fixture timestamp returns no events.
	empty, err := client.FilterLogEvents(ctx, &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName: aws.String(group),
		StartTime:    aws.Int64(time.Now().Add(-2 * time.Hour).UnixMilli()),
		EndTime:      aws.Int64(time.Now().Add(-time.Hour).UnixMilli()),
	})
	if err != nil {
		t.Fatalf("FilterLogEvents (stale window): %v", err)
	}
	if len(empty.Events) != 0 {
		t.Errorf("stale window returned %d events, want 0", len(empty.Events))
	}
}

func TestMockServerModelsLookupEvents(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 3, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(world.TrailEvents) == 0 {
		t.Fatal("list-basic world generated no trail events")
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := cloudtrail.New(cloudtrail.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	resource := world.TrailEvents[0].Resources[0].Name
	wantNames := world.Oracle.TrailEventNamesByResource[resource]
	if len(wantNames) == 0 {
		t.Fatalf("oracle has no trail event names for %q", resource)
	}

	out, err := client.LookupEvents(ctx, &cloudtrail.LookupEventsInput{
		StartTime: aws.Time(time.Now().Add(-time.Hour)),
		EndTime:   aws.Time(time.Now().Add(time.Minute)),
		LookupAttributes: []cttypes.LookupAttribute{{
			AttributeKey:   cttypes.LookupAttributeKeyResourceName,
			AttributeValue: aws.String(resource),
		}},
	})
	if err != nil {
		t.Fatalf("LookupEvents: %v", err)
	}
	if len(out.Events) != len(wantNames) {
		t.Fatalf("got %d events for %q, want %d", len(out.Events), resource, len(wantNames))
	}
	// Event history returns newest first; the oracle records chronological order.
	for i, e := range out.Events {
		want := wantNames[len(wantNames)-1-i]
		if aws.ToString(e.EventName) != want {
			t.Errorf("event[%d] name = %q, want %q (newest first)", i, aws.ToString(e.EventName), want)
		}
		if aws.ToString(e.Username) != "mock-operator" {
			t.Errorf("event[%d] username = %q, want mock-operator", i, aws.ToString(e.Username))
		}
		if aws.ToTime(e.EventTime).IsZero() {
			t.Errorf("event[%d] has zero EventTime", i)
		}
		if aws.ToString(e.CloudTrailEvent) == "" {
			t.Errorf("event[%d] has no CloudTrailEvent document", i)
		}
		if len(e.Resources) == 0 || aws.ToString(e.Resources[0].ResourceName) != resource {
			t.Errorf("event[%d] resources = %#v, want ResourceName %q", i, e.Resources, resource)
		}
	}

	// Unfiltered scope-wide lookup with MaxResults pages via NextToken and
	// observes every region-local event.
	var all []cttypes.Event
	var token *string
	pages := 0
	for {
		page, err := client.LookupEvents(ctx, &cloudtrail.LookupEventsInput{
			StartTime:  aws.Time(time.Now().Add(-time.Hour)),
			EndTime:    aws.Time(time.Now().Add(time.Minute)),
			MaxResults: aws.Int32(2),
			NextToken:  token,
		})
		if err != nil {
			t.Fatalf("LookupEvents (scope-wide): %v", err)
		}
		pages++
		all = append(all, page.Events...)
		if page.NextToken == nil {
			break
		}
		token = page.NextToken
	}
	if pages < 2 {
		t.Fatalf("expected token-chained pages with MaxResults 2, got %d page(s)", pages)
	}
	if len(all) != len(world.TrailEvents) {
		t.Fatalf("scope-wide lookup returned %d events, want %d", len(all), len(world.TrailEvents))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].EventTime.Before(aws.ToTime(all[i].EventTime)) {
			t.Fatalf("events not newest-first at index %d", i)
		}
	}

	// A window ending before every fixture returns no events.
	empty, err := client.LookupEvents(ctx, &cloudtrail.LookupEventsInput{
		StartTime: aws.Time(time.Now().Add(-2 * time.Hour)),
		EndTime:   aws.Time(time.Now().Add(-time.Hour)),
	})
	if err != nil {
		t.Fatalf("LookupEvents (stale window): %v", err)
	}
	if len(empty.Events) != 0 {
		t.Errorf("stale window returned %d events, want 0", len(empty.Events))
	}
}

package testworld

// Smithy-fidelity round-trip for cloudformation.DescribeStackEvents: the
// REAL generated cloudformation client (awsQuery/XML) drives the mock, so
// the generated deserializers prove the wire shape — StackEvents member
// wrapping, ResourceStatus enums, ISO8601 timestamps, optional
// ResourceStatusReason, NextToken paging — matches the smithy model.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
)

const testStackName = "app-prod"

// stackEventsWorld hand-builds a world with one stack row and a seeded event
// history big enough to page (the generated corpus profiles rarely draw
// AWS::CloudFormation::Stack, so the fixture path is exercised directly).
func stackEventsWorld() World {
	now := time.Now().UTC()
	world := World{
		Regions:  []string{"us-east-1"},
		Accounts: []Account{{ID: "111111111111", Name: "Test"}},
		ListResources: []ListPage{{
			Scope:     scopeID("us-east-1"),
			Region:    "us-east-1",
			TypeName:  cfnStackTypeName,
			Resources: []Resource{{Identifier: testStackName, Properties: `{"StackName":"app-prod"}`}},
		}},
		AWSMock: AWSMock{AllowedServices: []string{"cloudformation"}},
	}
	addStackEventFixtures(&world)
	// Pad the history past one mock page so the NextToken chain is real.
	for i := 0; i < streamPageSize; i++ {
		world.StackEvents = append(world.StackEvents, StackEventFixture{
			Region:            "us-east-1",
			StackName:         testStackName,
			EventID:           paddedEventID(i),
			LogicalResourceID: "AppQueue",
			ResourceType:      "AWS::SQS::Queue",
			ResourceStatus:    "UPDATE_COMPLETE",
			Timestamp:         now.Add(-time.Duration(i+60) * time.Minute).UnixMilli(),
		})
	}
	return world
}

func paddedEventID(i int) string {
	return "se-pad-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
}

func TestMockServerModelsDescribeStackEvents(t *testing.T) {
	world := stackEventsWorld()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := cloudformation.New(cloudformation.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	var all []string
	var token *string
	pages := 0
	var prev *time.Time
	for {
		out, err := client.DescribeStackEvents(ctx, &cloudformation.DescribeStackEventsInput{
			StackName: aws.String(testStackName),
			NextToken: token,
		})
		if err != nil {
			t.Fatalf("DescribeStackEvents: %v", err)
		}
		pages++
		for _, e := range out.StackEvents {
			if aws.ToString(e.StackName) != testStackName {
				t.Errorf("event %q stack = %q, want %q", aws.ToString(e.EventId), aws.ToString(e.StackName), testStackName)
			}
			if aws.ToString(e.EventId) == "" || aws.ToString(e.LogicalResourceId) == "" || e.ResourceStatus == "" {
				t.Errorf("event missing id/logical-id/status: %+v", e)
			}
			if e.Timestamp == nil {
				t.Fatalf("event %q has no timestamp", aws.ToString(e.EventId))
			}
			if prev != nil && e.Timestamp.After(*prev) {
				t.Errorf("event %q not newest-first", aws.ToString(e.EventId))
			}
			ts := aws.ToTime(e.Timestamp)
			prev = &ts
			all = append(all, aws.ToString(e.LogicalResourceId)+"/"+string(e.ResourceStatus))
		}
		if out.NextToken == nil {
			break
		}
		token = out.NextToken
	}
	if pages < 2 {
		t.Fatalf("%d events yielded %d page(s), want a NextToken chain", len(world.StackEvents), pages)
	}
	if len(all) != len(world.StackEvents) {
		t.Fatalf("fetched %d events, want %d", len(all), len(world.StackEvents))
	}

	// The oracle rows are chronological; the wire is newest-first. The
	// newest event must be the stack's terminal CREATE_COMPLETE and carry
	// the seeded reason on the oldest (User Initiated).
	oracle := world.Oracle.StackEventRowsByStack[testStackName]
	if len(oracle) == 0 {
		t.Fatal("oracle has no stack event rows")
	}
	if all[0] != oracle[len(oracle)-1] {
		t.Fatalf("newest event = %q, want oracle tail %q", all[0], oracle[len(oracle)-1])
	}

	// The optional ResourceStatusReason decodes when present.
	first, err := client.DescribeStackEvents(ctx, &cloudformation.DescribeStackEventsInput{StackName: aws.String(testStackName)})
	if err != nil {
		t.Fatalf("DescribeStackEvents (reason check): %v", err)
	}
	foundReason := false
	for _, e := range first.StackEvents {
		if aws.ToString(e.ResourceStatusReason) == "User Initiated" {
			foundReason = true
		}
	}
	if !foundReason {
		t.Error("seeded ResourceStatusReason did not round-trip")
	}

	// An unknown stack answers the service's ValidationError shape.
	_, err = client.DescribeStackEvents(ctx, &cloudformation.DescribeStackEventsInput{StackName: aws.String("no-such-stack")})
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("unknown stack error = %v, want ValidationError does-not-exist", err)
	}
}

func TestStackEventFixturesSeedOnlyForStackRows(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 9, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	// The mini corpus has no AWS::CloudFormation::Stack type: no fixtures.
	if len(world.StackEvents) != 0 {
		t.Fatalf("stack events seeded without stack rows: %d", len(world.StackEvents))
	}
}

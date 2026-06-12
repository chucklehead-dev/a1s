package testworld

// Smithy-fidelity round-trips for the CloudWatch alarm operations: the REAL
// generated cloudwatch client (v1.52.0, awsQuery/XML) drives the mock, so
// the generated deserializers prove the wire shapes — MetricAlarms member
// wrapping, ISO8601 timestamps, AlarmHistoryItems fields, NextToken paging —
// match the smithy model.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

func alarmsWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 7, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t), Alarms: true})
	if err != nil {
		t.Fatal(err)
	}
	return world
}

func alarmsClient(t *testing.T, world World) *cloudwatch.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return cloudwatch.New(cloudwatch.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
}

func TestMockServerModelsDescribeAlarms(t *testing.T) {
	world := alarmsWorld(t)
	if len(world.Oracle.AlarmsInAlarm) < 2 {
		t.Fatalf("alarm world seeded %d ALARM-state alarms, want at least 2", len(world.Oracle.AlarmsInAlarm))
	}
	client := alarmsClient(t, world)
	ctx := context.Background()

	// StateValue=ALARM returns exactly the seeded ALARM-state alarms.
	out, err := client.DescribeAlarms(ctx, &cloudwatch.DescribeAlarmsInput{StateValue: cwtypes.StateValueAlarm})
	if err != nil {
		t.Fatalf("DescribeAlarms: %v", err)
	}
	if got := len(out.MetricAlarms); got != len(world.Oracle.AlarmsInAlarm) {
		t.Fatalf("ALARM-state alarms = %d, want %d", got, len(world.Oracle.AlarmsInAlarm))
	}
	names := map[string]bool{}
	for _, a := range out.MetricAlarms {
		names[aws.ToString(a.AlarmName)] = true
		if a.StateValue != cwtypes.StateValueAlarm {
			t.Errorf("alarm %q state = %q, want ALARM", aws.ToString(a.AlarmName), a.StateValue)
		}
		if aws.ToString(a.AlarmArn) == "" || a.StateUpdatedTimestamp == nil {
			t.Errorf("alarm %q missing arn/state timestamp", aws.ToString(a.AlarmName))
		}
	}
	for _, want := range world.Oracle.AlarmsInAlarm {
		if !names[want] {
			t.Errorf("oracle alarm %q missing from response", want)
		}
	}

	// An unfiltered listing also carries the OK alarm.
	all, err := client.DescribeAlarms(ctx, &cloudwatch.DescribeAlarmsInput{})
	if err != nil {
		t.Fatalf("DescribeAlarms (unfiltered): %v", err)
	}
	if len(all.MetricAlarms) != len(world.Alarms) {
		t.Fatalf("unfiltered alarms = %d, want %d", len(all.MetricAlarms), len(world.Alarms))
	}

	// MaxRecords pages with a NextToken chain and never duplicates names.
	seen := map[string]bool{}
	var token *string
	pages := 0
	for {
		page, err := client.DescribeAlarms(ctx, &cloudwatch.DescribeAlarmsInput{MaxRecords: aws.Int32(1), NextToken: token})
		if err != nil {
			t.Fatalf("DescribeAlarms (paged): %v", err)
		}
		pages++
		for _, a := range page.MetricAlarms {
			name := aws.ToString(a.AlarmName)
			if seen[name] {
				t.Fatalf("alarm %q duplicated across pages", name)
			}
			seen[name] = true
		}
		if page.NextToken == nil {
			break
		}
		token = page.NextToken
	}
	if pages != len(world.Alarms) {
		t.Fatalf("MaxRecords=1 produced %d pages, want %d", pages, len(world.Alarms))
	}
}

func TestMockServerModelsDescribeAlarmHistory(t *testing.T) {
	world := alarmsWorld(t)
	client := alarmsClient(t, world)
	ctx := context.Background()

	wantTotal := 0
	for _, summaries := range world.Oracle.AlarmHistorySummaries {
		wantTotal += len(summaries)
	}
	end := time.Now().UTC()
	start := end.Add(-24 * time.Hour)

	var items []cwtypes.AlarmHistoryItem
	var token *string
	pages := 0
	for {
		out, err := client.DescribeAlarmHistory(ctx, &cloudwatch.DescribeAlarmHistoryInput{
			StartDate:       aws.Time(start),
			EndDate:         aws.Time(end),
			HistoryItemType: cwtypes.HistoryItemTypeStateUpdate,
			MaxRecords:      aws.Int32(3),
			NextToken:       token,
		})
		if err != nil {
			t.Fatalf("DescribeAlarmHistory: %v", err)
		}
		pages++
		items = append(items, out.AlarmHistoryItems...)
		if out.NextToken == nil {
			break
		}
		token = out.NextToken
	}
	if pages < 2 {
		t.Fatalf("MaxRecords=3 over %d items yielded %d page(s), want token chaining", wantTotal, pages)
	}
	if len(items) != wantTotal {
		t.Fatalf("history items = %d, want %d", len(items), wantTotal)
	}
	for i, item := range items {
		if item.HistoryItemType != cwtypes.HistoryItemTypeStateUpdate {
			t.Errorf("item[%d] type = %q, want StateUpdate", i, item.HistoryItemType)
		}
		if aws.ToString(item.AlarmName) == "" || aws.ToString(item.HistorySummary) == "" || aws.ToString(item.HistoryData) == "" {
			t.Errorf("item[%d] missing name/summary/data: %+v", i, item)
		}
		if item.Timestamp == nil || item.Timestamp.Before(start) || item.Timestamp.After(end) {
			t.Errorf("item[%d] timestamp %v outside window", i, item.Timestamp)
		}
		if i > 0 && item.Timestamp.After(*items[i-1].Timestamp) {
			t.Errorf("item[%d] not newest-first", i)
		}
	}

	// A stale window (entirely before the fixtures) yields nothing.
	stale, err := client.DescribeAlarmHistory(ctx, &cloudwatch.DescribeAlarmHistoryInput{
		StartDate:       aws.Time(end.Add(-48 * time.Hour)),
		EndDate:         aws.Time(end.Add(-25 * time.Hour)),
		HistoryItemType: cwtypes.HistoryItemTypeStateUpdate,
	})
	if err != nil {
		t.Fatalf("DescribeAlarmHistory (stale): %v", err)
	}
	if len(stale.AlarmHistoryItems) != 0 || stale.NextToken != nil {
		t.Fatalf("stale window returned %d items", len(stale.AlarmHistoryItems))
	}
}

func TestAlarmFixturesAreOptIn(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 7, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(world.Alarms) != 0 || len(world.Oracle.AlarmsInAlarm) != 0 {
		t.Fatalf("alarm fixtures seeded without GenerateOptions.Alarms: %d alarms", len(world.Alarms))
	}
	// The badge poll still gets a modeled, empty answer: zero ALARM count.
	client := alarmsClient(t, world)
	out, err := client.DescribeAlarms(context.Background(), &cloudwatch.DescribeAlarmsInput{StateValue: cwtypes.StateValueAlarm})
	if err != nil {
		t.Fatalf("DescribeAlarms on an alarm-less world: %v", err)
	}
	if len(out.MetricAlarms) != 0 || len(out.CompositeAlarms) != 0 {
		t.Fatal("alarm-less world returned alarms")
	}
}

func TestAlarmFixturesAreDeterministic(t *testing.T) {
	a := alarmsWorld(t)
	b := alarmsWorld(t)
	if len(a.Alarms) != len(b.Alarms) {
		t.Fatalf("alarm counts differ: %d vs %d", len(a.Alarms), len(b.Alarms))
	}
	for i := range a.Alarms {
		if a.Alarms[i].AlarmName != b.Alarms[i].AlarmName ||
			a.Alarms[i].StateValue != b.Alarms[i].StateValue ||
			len(a.Alarms[i].History) != len(b.Alarms[i].History) {
			t.Fatalf("alarm[%d] differs across identical generations: %+v vs %+v", i, a.Alarms[i], b.Alarms[i])
		}
		for j := range a.Alarms[i].History {
			if a.Alarms[i].History[j].Summary != b.Alarms[i].History[j].Summary {
				t.Fatalf("alarm[%d] history[%d] summary differs", i, j)
			}
		}
	}
}

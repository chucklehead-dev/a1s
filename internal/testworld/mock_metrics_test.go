package testworld

// Smithy-fidelity round-trip for cloudwatch.GetMetricData: the REAL generated
// cloudwatch client (v1.52.0, awsQuery/XML) drives the mock, so the generated
// deserializers prove the wire shape — MetricDataResults member wrapping,
// Timestamps/Values pairing, ISO8601 timestamps — matches the smithy model.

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

func TestMockServerModelsGetMetricData(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := cloudwatch.New(cloudwatch.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	end := time.Now().UTC()
	start := end.Add(-time.Hour)
	queries := []cwtypes.MetricDataQuery{
		{
			Id: aws.String("m0"),
			MetricStat: &cwtypes.MetricStat{
				Metric: &cwtypes.Metric{
					Namespace:  aws.String("AWS/Lambda"),
					MetricName: aws.String("Invocations"),
					Dimensions: []cwtypes.Dimension{{Name: aws.String("FunctionName"), Value: aws.String("my-func")}},
				},
				Period: aws.Int32(60),
				Stat:   aws.String("Sum"),
			},
			ReturnData: aws.Bool(true),
		},
		{
			Id: aws.String("m1"),
			MetricStat: &cwtypes.MetricStat{
				Metric: &cwtypes.Metric{
					Namespace:  aws.String("AWS/Lambda"),
					MetricName: aws.String("Errors"),
					Dimensions: []cwtypes.Dimension{{Name: aws.String("FunctionName"), Value: aws.String("my-func")}},
				},
				Period: aws.Int32(60),
				Stat:   aws.String("Sum"),
			},
			ReturnData: aws.Bool(true),
		},
	}
	out, err := client.GetMetricData(ctx, &cloudwatch.GetMetricDataInput{
		StartTime:         aws.Time(start),
		EndTime:           aws.Time(end),
		MetricDataQueries: queries,
		ScanBy:            cwtypes.ScanByTimestampDescending,
	})
	if err != nil {
		t.Fatalf("GetMetricData: %v", err)
	}
	if len(out.MetricDataResults) != 2 {
		t.Fatalf("got %d results, want 2 (one per query id)", len(out.MetricDataResults))
	}

	byID := map[string]cwtypes.MetricDataResult{}
	for _, r := range out.MetricDataResults {
		byID[aws.ToString(r.Id)] = r
	}
	for _, id := range []string{"m0", "m1"} {
		r, ok := byID[id]
		if !ok {
			t.Fatalf("result for %q missing", id)
		}
		if len(r.Timestamps) == 0 || len(r.Values) == 0 {
			t.Fatalf("result %q has no points", id)
		}
		if len(r.Timestamps) != len(r.Values) {
			t.Fatalf("result %q: %d timestamps vs %d values (must pair)", id, len(r.Timestamps), len(r.Values))
		}
		// ScanBy=TimestampDescending: timestamps arrive newest-first.
		for i := 1; i < len(r.Timestamps); i++ {
			if r.Timestamps[i].After(r.Timestamps[i-1]) {
				t.Errorf("result %q timestamps not descending at %d", id, i)
			}
			if r.Timestamps[i].Before(start.Add(-time.Minute)) || r.Timestamps[i].After(end.Add(time.Minute)) {
				t.Errorf("result %q timestamp %v outside window", id, r.Timestamps[i])
			}
		}
		if r.StatusCode != cwtypes.StatusCodeComplete {
			t.Errorf("result %q status %q, want Complete", id, r.StatusCode)
		}
	}

	// Determinism: distinct metric names yield distinct series.
	if sameSeries(byID["m0"].Values, byID["m1"].Values) {
		t.Error("distinct metrics returned identical series; mock series must vary by metric")
	}

	// Re-issuing the same batch yields byte-identical values (stable goldens).
	out2, err := client.GetMetricData(ctx, &cloudwatch.GetMetricDataInput{
		StartTime:         aws.Time(start),
		EndTime:           aws.Time(end),
		MetricDataQueries: queries,
		ScanBy:            cwtypes.ScanByTimestampDescending,
	})
	if err != nil {
		t.Fatalf("GetMetricData (repeat): %v", err)
	}
	for _, r := range out2.MetricDataResults {
		first := byID[aws.ToString(r.Id)]
		if !sameSeries(first.Values, r.Values) {
			t.Errorf("series for %q not deterministic across calls", aws.ToString(r.Id))
		}
	}
}

func sameSeries(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

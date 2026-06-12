package metrics

import (
	"testing"
	"time"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

func TestBuildBatchLambda(t *testing.T) {
	view := builtinView(t, "AWS::Lambda::Function")
	charts, queries, dropped := BuildBatch(view, "my-func", ScopeTokens{}, Ranges[DefaultRange])
	if len(dropped) != 0 {
		t.Fatalf("dropped = %v, want none", dropped)
	}
	if len(charts) != 4 || len(queries) != 4 {
		t.Fatalf("charts=%d queries=%d, want 4 each", len(charts), len(queries))
	}
	// Query ids are unique, lowercase-letter-led, and positionally tied.
	seen := map[string]bool{}
	for i, q := range queries {
		if q.ID == "" || q.ID[0] < 'a' || q.ID[0] > 'z' {
			t.Errorf("query %d id %q must start with a lowercase letter", i, q.ID)
		}
		if seen[q.ID] {
			t.Errorf("duplicate query id %q", q.ID)
		}
		seen[q.ID] = true
		if charts[i].QueryID != q.ID {
			t.Errorf("chart %d QueryID %q != query id %q", i, charts[i].QueryID, q.ID)
		}
		if q.Namespace != "AWS/Lambda" {
			t.Errorf("query %d namespace %q, want AWS/Lambda", i, q.Namespace)
		}
		if len(q.Dimensions) != 1 || q.Dimensions[0].Name != "FunctionName" || q.Dimensions[0].Value != "my-func" {
			t.Errorf("query %d dims %#v, want FunctionName=my-func", i, q.Dimensions)
		}
		if q.PeriodSecs != Ranges[DefaultRange].PeriodSecs {
			t.Errorf("query %d period %d, want %d", i, q.PeriodSecs, Ranges[DefaultRange].PeriodSecs)
		}
	}
}

func TestBuildBatchDropsUnderivable(t *testing.T) {
	view := builtinView(t, "AWS::SNS::Topic")
	// A malformed ARN (arn: prefix but too few fields) cannot derive the
	// TopicName dimension, so every SNS metric is dropped from the batch.
	charts, queries, dropped := BuildBatch(view, "arn:aws:sns:incomplete", ScopeTokens{}, Ranges[DefaultRange])
	if len(queries) != 0 || len(charts) != 0 {
		t.Fatalf("expected all SNS metrics dropped for bad id, got charts=%d queries=%d", len(charts), len(queries))
	}
	if len(dropped) != len(view.Charts) {
		t.Fatalf("dropped %d, want %d", len(dropped), len(view.Charts))
	}
}

// builtinView resolves the built-in catalog and returns the first view for a
// type, failing the test if the type is uncatalogued.
func builtinView(t *testing.T, typeName string) ResolvedView {
	t.Helper()
	cat := builtinCatalog(t)
	views := cat.ViewsForType(typeName)
	if len(views) == 0 {
		t.Fatalf("%s not catalogued", typeName)
	}
	return views[0]
}

func TestRangePeriodMonotonic(t *testing.T) {
	// Coarser ranges must use a coarser (>=) period (CloudWatch's age-vs-period
	// rules) and there must be exactly the 1h/3h/24h/7d ladder.
	want := []string{"1h", "3h", "24h", "7d"}
	if len(Ranges) != len(want) {
		t.Fatalf("Ranges has %d entries, want %d", len(Ranges), len(want))
	}
	for i, r := range Ranges {
		if r.Label != want[i] {
			t.Errorf("range %d label %q, want %q", i, r.Label, want[i])
		}
		if i > 0 && r.PeriodSecs < Ranges[i-1].PeriodSecs {
			t.Errorf("range %d period %d < previous %d", i, r.PeriodSecs, Ranges[i-1].PeriodSecs)
		}
	}
}

func TestApplySeriesWindowsOldestFirst(t *testing.T) {
	charts := []Chart{
		{Label: "Invocations", QueryID: "m0"},
		{Label: "Errors", QueryID: "m1"},
	}
	base := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	// Service returns points newest-first (ScanBy TimestampDescending).
	series := []awsclient.MetricSeries{
		{ID: "m0", Points: []awsclient.MetricPoint{
			{Timestamp: base.Add(2 * time.Minute), Value: 30},
			{Timestamp: base.Add(time.Minute), Value: 20},
			{Timestamp: base, Value: 10},
		}},
		// m1 returns no series at all.
	}
	got := ApplySeries(charts, series)
	if len(got) != 2 {
		t.Fatalf("got %d charts, want 2", len(got))
	}
	if !got[0].Loaded || !got[1].Loaded {
		t.Error("both charts should be marked Loaded")
	}
	wantVals := []float64{10, 20, 30} // reversed to oldest-first
	if len(got[0].Values) != 3 {
		t.Fatalf("m0 values = %#v, want 3", got[0].Values)
	}
	for i, v := range wantVals {
		if got[0].Values[i] != v {
			t.Errorf("m0 value %d = %v, want %v", i, got[0].Values[i], v)
		}
	}
	if len(got[1].Values) != 0 {
		t.Errorf("m1 (no series) values = %#v, want empty", got[1].Values)
	}
}

func TestWindowEnding(t *testing.T) {
	end := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	start, e := WindowEnding(end, Ranges[0]) // 1h
	if !e.Equal(end) {
		t.Errorf("end = %v, want %v", e, end)
	}
	if want := end.Add(-time.Hour); !start.Equal(want) {
		t.Errorf("start = %v, want %v", start, want)
	}
}

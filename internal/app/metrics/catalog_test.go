package metrics

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// builtinCatalog resolves the embedded built-in catalog with no user section.
func builtinCatalog(t *testing.T) Catalog {
	t.Helper()
	cat, warnings := Resolve(config.DefaultMetrics(), config.MetricsSettings{})
	if len(warnings) != 0 {
		t.Fatalf("built-in catalog resolved with warnings: %v", warnings)
	}
	return cat
}

// TestDefaultMetricsResolveClean is the pinned build-defect guard: the embedded
// defaults must parse and resolve warning-free (replaces the former init()
// panic and TestCatalogParses).
func TestDefaultMetricsResolveClean(t *testing.T) {
	cat, warnings := Resolve(config.DefaultMetrics(), config.MetricsSettings{})
	if len(warnings) != 0 {
		t.Fatalf("embedded defaults must resolve warning-free; got: %v", warnings)
	}
	if len(cat.Types()) == 0 {
		t.Fatal("resolved built-in catalog is empty")
	}
	// Every built-in type ships exactly one view named "default" with 1..4
	// charts and a non-empty effective namespace.
	for _, typeName := range cat.Types() {
		views := cat.ViewsForType(typeName)
		if len(views) != 1 {
			t.Errorf("%s: %d built-in views, want 1", typeName, len(views))
		}
		if views[0].Name != "default" {
			t.Errorf("%s: built-in view named %q, want \"default\"", typeName, views[0].Name)
		}
		if n := len(views[0].Charts); n < 1 || n > MaxChartsPerView {
			t.Errorf("%s: %d charts, want 1..%d", typeName, n, MaxChartsPerView)
		}
		for _, c := range views[0].Charts {
			if c.Namespace == "" || c.Metric == "" || c.Stat == "" {
				t.Errorf("%s: incomplete chart %q", typeName, c.Label)
			}
		}
	}
}

// TestCatalogCoversExpectedTypes pins the shipped type set so a regression in
// the embedded asset is loud.
func TestCatalogCoversExpectedTypes(t *testing.T) {
	cat := builtinCatalog(t)
	want := []string{
		"AWS::Lambda::Function",
		"AWS::DynamoDB::Table",
		"AWS::SQS::Queue",
		"AWS::SNS::Topic",
		"AWS::EC2::Instance",
		"AWS::RDS::DBInstance",
		"AWS::ECS::Service",
		"AWS::ElasticLoadBalancingV2::LoadBalancer",
		"AWS::Logs::LogGroup",
	}
	for _, typeName := range want {
		if !cat.HasType(typeName) {
			t.Errorf("catalog missing expected type %q", typeName)
		}
	}
}

func TestHasTypeAbsent(t *testing.T) {
	cat := builtinCatalog(t)
	if cat.HasType("AWS::Nonexistent::Type") {
		t.Error("HasType returned true for an uncatalogued type")
	}
	if v := cat.ViewsForType("AWS::Nonexistent::Type"); len(v) != 0 {
		t.Errorf("ViewsForType returned %d views for an uncatalogued type", len(v))
	}
}

// TestResolveOverrideReplacesBuiltin: a user view named "default" replaces the
// built-in wholly.
func TestResolveOverrideReplacesBuiltin(t *testing.T) {
	user := config.MetricsSettings{
		Views: map[string][]config.MetricView{
			"AWS::Lambda::Function": {{
				Name:      "default",
				Namespace: "AWS/Lambda",
				Charts: []config.MetricChart{
					{Label: "Only invocations", Metric: "Invocations", Stat: "Sum", Dimensions: map[string]string{"FunctionName": "{identifier}"}},
				},
			}},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	views := cat.ViewsForType("AWS::Lambda::Function")
	if len(views) != 1 {
		t.Fatalf("want 1 view after override, got %d", len(views))
	}
	if len(views[0].Charts) != 1 || views[0].Charts[0].Label != "Only invocations" {
		t.Fatalf("override did not replace the built-in wholly: %#v", views[0].Charts)
	}
}

// TestResolveAppendsNewView: a new name appends after the built-ins.
func TestResolveAppendsNewView(t *testing.T) {
	user := config.MetricsSettings{
		Views: map[string][]config.MetricView{
			"AWS::Lambda::Function": {{
				Name:      "concurrency",
				Namespace: "AWS/Lambda",
				Range:     "3h",
				Charts: []config.MetricChart{
					{Label: "Concurrent", Metric: "ConcurrentExecutions", Stat: "Maximum", Dimensions: map[string]string{"FunctionName": "{identifier}"}},
				},
			}},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	views := cat.ViewsForType("AWS::Lambda::Function")
	if len(views) != 2 {
		t.Fatalf("want 2 views (default + concurrency), got %d", len(views))
	}
	if views[0].Name != "default" || views[1].Name != "concurrency" {
		t.Fatalf("view order = [%s, %s], want [default, concurrency]", views[0].Name, views[1].Name)
	}
	if got := Ranges[views[1].RangeIx].Label; got != "3h" {
		t.Errorf("concurrency opens at %q, want 3h", got)
	}
}

// TestResolveSuppressesWithEmptyCharts: charts: [] removes the same-named view;
// a type with no remaining views uncatalogues.
func TestResolveSuppressesWithEmptyCharts(t *testing.T) {
	user := config.MetricsSettings{
		Views: map[string][]config.MetricView{
			"AWS::SQS::Queue": {{Name: "default", Charts: []config.MetricChart{}}},
		},
	}
	cat, _ := Resolve(config.DefaultMetrics(), user)
	if cat.HasType("AWS::SQS::Queue") {
		t.Error("suppressing the only view should uncatalogue the type")
	}
}

// TestResolveTruncatesOverFour warns and truncates >4 charts.
func TestResolveTruncatesOverFour(t *testing.T) {
	charts := make([]config.MetricChart, 6)
	for i := range charts {
		charts[i] = config.MetricChart{Metric: "M", Stat: "Sum", Namespace: "X", Dimensions: map[string]string{"D": "lit"}}
	}
	user := config.MetricsSettings{
		Views: map[string][]config.MetricView{
			"AWS::Lambda::Function": {{Name: "default", Charts: charts}},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) == 0 {
		t.Fatal("expected a truncation warning")
	}
	views := cat.ViewsForType("AWS::Lambda::Function")
	if len(views[0].Charts) != MaxChartsPerView {
		t.Fatalf("truncated to %d charts, want %d", len(views[0].Charts), MaxChartsPerView)
	}
}

// TestResolveDropsInvalidStat warns and drops a chart with a bad stat.
func TestResolveDropsInvalidStat(t *testing.T) {
	user := config.MetricsSettings{
		Views: map[string][]config.MetricView{
			"AWS::Lambda::Function": {{
				Name:      "default",
				Namespace: "AWS/Lambda",
				Charts: []config.MetricChart{
					{Label: "good", Metric: "Invocations", Stat: "Sum", Dimensions: map[string]string{"FunctionName": "{identifier}"}},
					{Label: "bad", Metric: "Errors", Stat: "Bogus", Dimensions: map[string]string{"FunctionName": "{identifier}"}},
				},
			}},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) == 0 {
		t.Fatal("expected a stat warning")
	}
	views := cat.ViewsForType("AWS::Lambda::Function")
	if len(views[0].Charts) != 1 || views[0].Charts[0].Label != "good" {
		t.Fatalf("bad-stat chart not dropped: %#v", views[0].Charts)
	}
}

// TestResolveCustomRejectsRowToken: a row token in a custom view drops the chart.
func TestResolveCustomRejectsRowToken(t *testing.T) {
	user := config.MetricsSettings{
		Custom: map[string]config.MetricView{
			"health": {
				Charts: []config.MetricChart{
					{Label: "row", Metric: "M", Stat: "Sum", Namespace: "X", Dimensions: map[string]string{"D": "{identifier}"}},
				},
			},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) == 0 {
		t.Fatal("expected a row-token-in-custom warning")
	}
	if _, ok := cat.Custom("health"); ok {
		t.Error("custom view with only a row-token chart should be dropped")
	}
}

// TestResolveCustomScopeTokenOK: scope tokens are legal in custom views.
func TestResolveCustomScopeTokenOK(t *testing.T) {
	user := config.MetricsSettings{
		Custom: map[string]config.MetricView{
			"health": {
				Range: "24h",
				Charts: []config.MetricChart{
					{Label: "regional", Metric: "M", Stat: "Sum", Namespace: "X", Dimensions: map[string]string{"Region": "{region}"}},
				},
			},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	v, ok := cat.Custom("health")
	if !ok {
		t.Fatal("custom view dropped")
	}
	if got := Ranges[v.RangeIx].Label; got != "24h" {
		t.Errorf("custom view opens at %q, want 24h", got)
	}
	if names := cat.CustomNames(); len(names) != 1 || names[0] != "health" {
		t.Errorf("CustomNames = %v, want [health]", names)
	}
}

// TestResolveDropsBadPeriod warns and drops a sub-60/non-multiple period.
func TestResolveDropsBadPeriod(t *testing.T) {
	user := config.MetricsSettings{
		Views: map[string][]config.MetricView{
			"AWS::Lambda::Function": {{
				Name:      "default",
				Namespace: "AWS/Lambda",
				Charts: []config.MetricChart{
					{Metric: "Invocations", Stat: "Sum", Period: 45, Dimensions: map[string]string{"FunctionName": "{identifier}"}},
				},
			}},
		},
	}
	cat, warnings := Resolve(config.DefaultMetrics(), user)
	if len(warnings) == 0 {
		t.Fatal("expected a period warning")
	}
	views := cat.ViewsForType("AWS::Lambda::Function")
	if views[0].Charts[0].Period != 0 {
		t.Errorf("bad period not dropped: %d", views[0].Charts[0].Period)
	}
}

func TestValidStat(t *testing.T) {
	good := []string{"Average", "Sum", "Minimum", "Maximum", "SampleCount", "p99", "p99.9", "p0", "tm90", "tm99.99"}
	for _, s := range good {
		if !validStat(s) {
			t.Errorf("validStat(%q) = false, want true", s)
		}
	}
	bad := []string{"", "avg", "p", "p9x", "tm", "pp99", "p9999", "p99.", "median"}
	for _, s := range bad {
		if validStat(s) {
			t.Errorf("validStat(%q) = true, want false", s)
		}
	}
}

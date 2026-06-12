package main

// Metrics pane tests: hotkey gating (catalogued vs uncatalogued), overlay
// routing, range stepping, stale-result drops, and the series-load path.
// Pure-state tier — commands are discarded; a fake getter stands in for AWS.

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/metrics"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// fakeMetricsGetter is a canned MetricsGetter that echoes one series per
// requested query id with a deterministic two-point series.
type fakeMetricsGetter struct {
	calls int
}

func (f *fakeMetricsGetter) GetMetricData(_ context.Context, queries []awsclient.MetricQuery, _, _ time.Time) ([]awsclient.MetricSeries, error) {
	f.calls++
	now := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	out := make([]awsclient.MetricSeries, 0, len(queries))
	for i, q := range queries {
		out = append(out, awsclient.MetricSeries{
			ID:    q.ID,
			Label: q.MetricName,
			Points: []awsclient.MetricPoint{
				{Timestamp: now, Value: float64(10 + i)},
				{Timestamp: now.Add(-time.Minute), Value: float64(20 + i)},
			},
		})
	}
	return out, nil
}

// browsingMetrics is browsingWithRows with the metrics getter stubbed and the
// cursor on the first sample row.
func browsingMetrics(t *testing.T, typeName string, getter awsclient.MetricsGetter) model {
	t.Helper()
	m := browsingWithRows(t)
	m.aws.typeName = typeName
	m.providers.metrics = func(*awsSession) metricsGetter { return getter }
	return m
}

func TestMetricsHotkeyGatedByCatalog(t *testing.T) {
	// Uncatalogued type: `M` is a no-op with a status note, never an overlay.
	m := browsingMetrics(t, "AWS::Mock::Widget", &fakeMetricsGetter{})
	m = step(m, hotkey('M'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after 'M' on uncatalogued type, want none", m.overlay)
	}
	if m.status == "" {
		t.Error("uncatalogued 'M' should set a status note")
	}

	// Catalogued type opens the pane on the selected row.
	m = browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{})
	m = step(m, hotkey('M'))
	if m.overlay != overlayMetrics {
		t.Fatalf("overlay = %v after 'M' on Lambda, want overlayMetrics", m.overlay)
	}
	if got := m.metrics.Pane.Target; got != "bucket-alpha" {
		t.Fatalf("pane target = %q, want the row identifier", got)
	}
	if n := len(m.metrics.Pane.Charts); n != 4 {
		t.Fatalf("Lambda pane has %d charts, want 4", n)
	}
}

func TestMetricsAvailableRequiresRow(t *testing.T) {
	m := browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{})
	m.browse.List.Reset() // no rows / no selection
	if m.metricsAvailable() {
		t.Error("metricsAvailable should be false with no selected row")
	}
}

func TestMetricsLoadAppliesSeries(t *testing.T) {
	getter := &fakeMetricsGetter{}
	m := browsingMetrics(t, "AWS::Lambda::Function", getter)
	// OpenPane returns the batched load cmd directly (openMetrics wraps it in a
	// SetBusy batch); run it and feed the result.
	load := m.metrics.OpenPane(metrics.OpenParams{
		Getter:     getter,
		Limiter:    m.metrics.Session.MetricLimiter,
		RateKey:    m.detailRateKeyForScope(m.browseScope()),
		Views:      m.metricsCatalog().ViewsForType("AWS::Lambda::Function"),
		Target:     "bucket-alpha",
		Identifier: "bucket-alpha",
		TypeName:   "AWS::Lambda::Function",
	})
	if load == nil {
		t.Fatal("OpenPane returned no load command")
	}
	msg := load()
	series, ok := msg.(metrics.SeriesMsg)
	if !ok {
		t.Fatalf("load produced %T, want metrics.SeriesMsg", msg)
	}
	if getter.calls != 1 {
		t.Fatalf("getter called %d times, want exactly 1 (one batched call)", getter.calls)
	}
	m = step(m, series)
	for i, c := range m.metrics.Pane.Charts {
		if !c.Loaded {
			t.Errorf("chart %d not marked Loaded after series", i)
		}
		if len(c.Values) != 2 {
			t.Errorf("chart %d has %d values, want 2", i, len(c.Values))
		}
	}
}

func TestMetricsStaleSeriesDropped(t *testing.T) {
	m := browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{})
	m = step(m, hotkey('M'))
	staleGen := m.metrics.Pane.Gen
	// Refresh bumps the generation; a series from the previous gen must drop.
	_ = m.metrics.Refresh(&m)
	m = step(m, metrics.SeriesMsg{Gen: staleGen, Series: []awsclient.MetricSeries{{ID: "m0", Points: []awsclient.MetricPoint{{Value: 99}}}}})
	for i, c := range m.metrics.Pane.Charts {
		if c.Loaded {
			t.Errorf("chart %d marked Loaded by a stale (gen %d) series", i, staleGen)
		}
	}
}

func TestMetricsRangeStep(t *testing.T) {
	m := browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{})
	m = step(m, hotkey('M'))
	if got := m.metrics.Pane.Range().Label; got != "1h" {
		t.Fatalf("pane opens at %q, want 1h", got)
	}
	// `[` widens the range.
	m = step(m, hotkey('['))
	if got := m.metrics.Pane.Range().Label; got != "3h" {
		t.Fatalf("after '[' range = %q, want 3h", got)
	}
	// `]` narrows it back.
	m = step(m, hotkey(']'))
	if got := m.metrics.Pane.Range().Label; got != "1h" {
		t.Fatalf("after ']' range = %q, want 1h", got)
	}
}

func TestMetricsEscCloses(t *testing.T) {
	m := browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{})
	m = step(m, hotkey('M'))
	if m.overlay != overlayMetrics {
		t.Fatalf("overlay = %v, want overlayMetrics", m.overlay)
	}
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after esc, want none", m.overlay)
	}
}

// withTwoLambdaViews installs a resolved catalog where Lambda has two views
// (default + a 3h "concurrency" view) so the cycling path can be exercised.
func withTwoLambdaViews(t *testing.T, m model) model {
	t.Helper()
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
	cat, warnings := metrics.Resolve(config.DefaultMetrics(), user)
	if len(warnings) != 0 {
		t.Fatalf("unexpected resolve warnings: %v", warnings)
	}
	m.metrics.Session.Catalog = cat
	return m
}

func TestMetricsCyclesViews(t *testing.T) {
	m := withTwoLambdaViews(t, browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{}))
	m = step(m, hotkey('M'))
	if got := len(m.metrics.Pane.Views); got != 2 {
		t.Fatalf("pane has %d views, want 2", got)
	}
	if got := m.metrics.Pane.CurrentView().Name; got != "default" {
		t.Fatalf("opens on %q, want default", got)
	}
	if got := m.metrics.Pane.Range().Label; got != "1h" {
		t.Fatalf("default view opens at %q, want 1h", got)
	}
	// tab advances to the appended view, opening at its 3h rung.
	m = step(m, keyName(tea.KeyTab))
	if got := m.metrics.Pane.CurrentView().Name; got != "concurrency" {
		t.Fatalf("after tab on %q, want concurrency", got)
	}
	if got := m.metrics.Pane.Range().Label; got != "3h" {
		t.Fatalf("concurrency view opens at %q, want 3h", got)
	}
	if got := len(m.metrics.Pane.Charts); got != 1 {
		t.Fatalf("concurrency view has %d charts, want 1", got)
	}
	// shift+tab wraps back to default.
	m = step(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if got := m.metrics.Pane.CurrentView().Name; got != "default" {
		t.Fatalf("after shift+tab, view = %q, want default", got)
	}
}

func TestMetricsSingleViewTabNoOp(t *testing.T) {
	m := browsingMetrics(t, "AWS::Lambda::Function", &fakeMetricsGetter{})
	m = step(m, hotkey('M'))
	gen := m.metrics.Pane.Gen
	m = step(m, keyName(tea.KeyTab))
	if m.metrics.Pane.Gen != gen {
		t.Fatalf("tab bumped the generation on a single-view pane (gen %d -> %d)", gen, m.metrics.Pane.Gen)
	}
	if m.metrics.Pane.CurrentView().Name != "default" {
		t.Fatalf("single-view tab changed the view to %q", m.metrics.Pane.CurrentView().Name)
	}
}

// withCustomMetricsView installs a resolved catalog with one custom view
// "health" that uses a literal dimension (so it resolves against any scope).
func withCustomMetricsView(t *testing.T, m model, getter awsclient.MetricsGetter) model {
	t.Helper()
	user := config.MetricsSettings{
		Custom: map[string]config.MetricView{
			"health": {
				Range: "24h",
				Charts: []config.MetricChart{
					{Label: "API 5XX", Namespace: "AWS/ApiGateway", Metric: "5XXError", Stat: "Sum", Dimensions: map[string]string{"ApiName": "payments-api"}},
				},
			},
		},
	}
	cat, warnings := metrics.Resolve(config.DefaultMetrics(), user)
	if len(warnings) != 0 {
		t.Fatalf("unexpected resolve warnings: %v", warnings)
	}
	m.metrics.Session.Catalog = cat
	m.providers.metrics = func(*awsSession) metricsGetter { return getter }
	return m
}

func TestOpenCustomMetricsView(t *testing.T) {
	m := withCustomMetricsView(t, browsingWithRows(t), &fakeMetricsGetter{})
	cmd := m.openCustomMetrics("health")
	if cmd == nil {
		t.Fatal("openCustomMetrics returned no load command")
	}
	if m.overlay != overlayMetrics {
		t.Fatalf("overlay = %v, want overlayMetrics", m.overlay)
	}
	if m.metrics.Pane.Target != "health" {
		t.Fatalf("pane target = %q, want the view name", m.metrics.Pane.Target)
	}
	if m.metrics.Pane.TypeName != "" {
		t.Fatalf("custom view should carry no type name, got %q", m.metrics.Pane.TypeName)
	}
	if got := m.metrics.Pane.Range().Label; got != "24h" {
		t.Fatalf("custom view opens at %q, want its 24h range", got)
	}
	if n := len(m.metrics.Pane.Charts); n != 1 {
		t.Fatalf("custom view has %d charts, want 1", n)
	}
}

func TestOpenCustomMetricsRefusesGroupScope(t *testing.T) {
	m := withCustomMetricsView(t, browsingWithRows(t), &fakeMetricsGetter{})
	// Make the active scope a group: custom views need a single region.
	m.activeGroupScopeID = "all-prod"
	cmd := m.openCustomMetrics("health")
	if cmd != nil {
		t.Fatal("expected no command when refusing a group scope")
	}
	if m.overlay == overlayMetrics {
		t.Fatal("group scope must not open the metrics pane")
	}
	if m.status == "" {
		t.Error("group-scope refusal should set a status hint")
	}
}

func TestOpenCustomMetricsUnknownName(t *testing.T) {
	m := withCustomMetricsView(t, browsingWithRows(t), &fakeMetricsGetter{})
	cmd := m.openCustomMetrics("nope")
	if cmd != nil {
		t.Fatal("unknown view should not load")
	}
	if m.overlay == overlayMetrics {
		t.Fatal("unknown view must not open the pane")
	}
	if m.status == "" {
		t.Error("unknown view should set a status hint")
	}
}

func TestResolveMetricsCommandGrammar(t *testing.T) {
	m := withCustomMetricsView(t, browsingWithRows(t), &fakeMetricsGetter{})
	// Bare :metrics lists usage (error intent with the listing).
	if got := resolveMetricsCommand(&m, []string{"metrics"}); got.kind != commandPaletteErrorIntent {
		t.Errorf("bare :metrics kind = %v, want error/usage", got.kind)
	}
	// :metrics health is a metrics intent carrying the name.
	got := resolveMetricsCommand(&m, []string{"metrics", "health"})
	if got.kind != commandPaletteMetricsIntent || got.metricsView != "health" {
		t.Errorf(":metrics health = %#v, want metrics intent for health", got)
	}
	// Too many args is an error.
	if got := resolveMetricsCommand(&m, []string{"metrics", "a", "b"}); got.kind != commandPaletteErrorIntent {
		t.Errorf(":metrics a b kind = %v, want error", got.kind)
	}
}

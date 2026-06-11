package metrics

import (
	"time"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TimeRange is one selectable metrics window, narrowest first. The pane steps
// through this ladder with the stream pane's [/] convention. Period is the
// GetMetricData aggregation granularity, chosen so each range yields roughly
// 60 buckets — legible in a half-pane sparkline and within CloudWatch's
// period-vs-age rules (>=60s for <15d, >=300s beyond).
type TimeRange struct {
	Label      string
	Duration   time.Duration
	PeriodSecs int32
}

// Ranges is the time-range ladder: 1h, 3h, 24h, 7d (the spec's set).
var Ranges = []TimeRange{
	{Label: "1h", Duration: time.Hour, PeriodSecs: 60},
	{Label: "3h", Duration: 3 * time.Hour, PeriodSecs: 300},
	{Label: "24h", Duration: 24 * time.Hour, PeriodSecs: 900},
	{Label: "7d", Duration: 7 * 24 * time.Hour, PeriodSecs: 3600},
}

// DefaultRange is the range a freshly opened pane uses (1h).
const DefaultRange = 0

// ClampRange bounds a range index into Ranges.
func ClampRange(i int) int {
	if i < 0 {
		return 0
	}
	if i >= len(Ranges) {
		return len(Ranges) - 1
	}
	return i
}

// Chart is one resolved preset metric ready to render: its label, the query
// id that ties it to its returned series, and (after a load) its windowed
// values oldest-first. Charts with no derivable dimensions are dropped before
// the batch, so every Chart here carries a real query.
type Chart struct {
	Label   string
	QueryID string
	Values  []float64
	// Loaded is set once a series (possibly empty) has arrived for this chart.
	Loaded bool
}

// BuildBatch resolves a catalogued type's preset metrics into a batched
// GetMetricData query set for one resource identifier over the given range.
// Metrics whose dimensions cannot be derived from the identifier are dropped
// (and reported via dropped) rather than querying a bogus series. The returned
// charts and queries share query ids positionally.
func BuildBatch(tm TypeMetrics, identifier string, r TimeRange) (charts []Chart, queries []awsclient.MetricQuery, dropped []string) {
	for i, preset := range tm.Metrics {
		dims, ok := DeriveDimensions(preset.Dimensions, identifier)
		if !ok {
			dropped = append(dropped, preset.Label)
			continue
		}
		// Query ids must be unique and start with a lowercase letter.
		id := queryID(i)
		queries = append(queries, awsclient.MetricQuery{
			ID:         id,
			Namespace:  tm.Namespace,
			MetricName: preset.MetricName,
			Stat:       preset.Stat,
			Dimensions: dims,
			PeriodSecs: r.PeriodSecs,
		})
		charts = append(charts, Chart{Label: preset.Label, QueryID: id})
	}
	return charts, queries, dropped
}

// queryID builds the per-batch query id for the i-th preset ("m0".."m3").
func queryID(i int) string {
	return "m" + string(rune('0'+i))
}

// WindowEnding builds the [start, end] range covering r.Duration up to end.
func WindowEnding(end time.Time, r TimeRange) (start, e time.Time) {
	return end.Add(-r.Duration), end
}

// ApplySeries folds returned series into the chart set by query id, windowing
// each series' points oldest-first into a plain []float64 for the sparkline.
// A chart with no matching series (or an empty series) is marked Loaded with
// no values — the chart wrapper renders that as an explicit "no data" cell.
func ApplySeries(charts []Chart, series []awsclient.MetricSeries) []Chart {
	byID := make(map[string]awsclient.MetricSeries, len(series))
	for _, s := range series {
		byID[s.ID] = s
	}
	out := make([]Chart, len(charts))
	for i, c := range charts {
		c.Loaded = true
		if s, ok := byID[c.QueryID]; ok {
			c.Values = windowValues(s)
		} else {
			c.Values = nil
		}
		out[i] = c
	}
	return out
}

// windowValues sorts a series' points oldest-first and returns their values.
// GetMetricData returns points newest-first (ScanBy TimestampDescending), so
// the chart reads left-to-right as time forward after the reversal.
func windowValues(s awsclient.MetricSeries) []float64 {
	points := append([]awsclient.MetricPoint(nil), s.Points...)
	// Reverse: newest-first -> oldest-first. Points are already monotonic in
	// timestamp from the service, so a reverse is sufficient (and stable).
	for i, j := 0, len(points)-1; i < j; i, j = i+1, j-1 {
		points[i], points[j] = points[j], points[i]
	}
	values := make([]float64, 0, len(points))
	for _, p := range points {
		values = append(values, p.Value)
	}
	return values
}

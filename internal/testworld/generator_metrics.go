package testworld

// Metrics oracle: records the catalogued metrics-pane chart labels for a
// world's active type. The series themselves are served deterministically by
// the GetMetricData mock (mock_metrics.go) as a pure function of the requested
// query ids, so no per-row series fixture is stored; the oracle records WHICH
// charts the pane should show (the catalog labels) for assertion.

import "github.com/chucklehead-dev/a1s/internal/app/metrics"

// recordMetricChartLabels stamps the active type's catalogued chart labels onto
// the oracle when the type is metrics-catalogued. Idempotent: the same type is
// recorded once per region pass, overwriting with the same value.
func recordMetricChartLabels(world *World, typeName string) {
	tm, ok := metrics.ForType(typeName)
	if !ok {
		return
	}
	labels := make([]string, 0, len(tm.Metrics))
	for _, m := range tm.Metrics {
		labels = append(labels, m.Label)
	}
	world.Oracle.MetricChartLabels = labels
}

package testworld

// Metrics oracle: records the catalogued metrics-pane chart labels for a
// world's active type. The series themselves are served deterministically by
// the GetMetricData mock (mock_metrics.go) as a pure function of the requested
// query ids, so no per-row series fixture is stored; the oracle records WHICH
// charts the pane should show (the built-in default view's labels) for
// assertion.

import (
	"github.com/chucklehead-dev/a1s/internal/app/metrics"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// builtinMetricsCatalog is the resolved built-in catalog (no user section),
// shared across oracle records. The embedded defaults resolve warning-free, so
// the warnings are discarded here.
var builtinMetricsCatalog = func() metrics.Catalog {
	cat, _ := metrics.Resolve(config.DefaultMetrics(), config.MetricsSettings{})
	return cat
}()

// recordMetricChartLabels stamps the active type's first built-in view's chart
// labels onto the oracle when the type is metrics-catalogued. Idempotent: the
// same type is recorded once per region pass, overwriting with the same value.
func recordMetricChartLabels(world *World, typeName string) {
	views := builtinMetricsCatalog.ViewsForType(typeName)
	if len(views) == 0 {
		return
	}
	charts := views[0].Charts
	labels := make([]string, 0, len(charts))
	for _, c := range charts {
		labels = append(labels, c.Label)
	}
	world.Oracle.MetricChartLabels = labels
}

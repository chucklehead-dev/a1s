// Package metrics owns the CloudWatch metrics pane's domain logic: the
// resolved type -> named-view catalog (built-in defaults merged with the user's
// `metrics:` config section), the batched GetMetricData query construction
// (dimension values are literal-with-{token} templates derived from a row's
// identifier and scope), and the series windowing that buckets returned points
// for the chart wrapper.
//
// It follows the cluster carve conventions: AWS reads go through
// internal/awsclient (awsclient.MetricsGetter), async results are stale-guarded
// by the pane's own generation, and app effects cross a small compile-asserted
// Host facade. UI shaping stays in cmd/a1s; rendering in internal/tui/chart.
//
// The catalog is an instance (Catalog), resolved once at startup via Resolve
// from the embedded built-ins (config.DefaultMetrics) and the user's section;
// the merge + validation + template compilation all live in this file so the
// startup warnings and the runtime behavior cannot drift.
package metrics

import "sort"

// MaxChartsPerView is the hard per-view chart cap. It is a cost guardrail
// (every pane load is one GetMetricData call billing per metric) as much as a
// layout one: chart.Grid lays out 1..4 cells legibly.
const MaxChartsPerView = 4

// Dimension value template token names. A dimension value is a literal string
// with {token} substitution; these are the only recognized tokens. The first
// six are the row-derivation recipes (available under views:, derived from the
// resource row identifier); the last two are scope tokens (available in both
// views: and custom:, resolved app-side at open time).
const (
	TokenIdentifier  = "identifier"        // the row identifier, verbatim
	TokenQueueName   = "queue-name"        // last '/' segment of the identifier (SQS)
	TokenARNFinalSeg = "arn-final-segment" // last ':'/'/' segment of an ARN resource (SNS)
	TokenECSCluster  = "ecs-cluster"       // cluster from the ECS identifier
	TokenECSService  = "ecs-service"       // service from the ECS identifier
	TokenALBID       = "alb-id"            // "app/<name>/<id>" from the LB ARN
	TokenRegion      = "region"            // origin/active scope region
	TokenAccountID   = "accountId"         // origin/active scope account id
)

// rowTokens is the set of tokens that derive from the resource row identifier;
// they are only valid in views: (a custom view has no row to derive from).
var rowTokens = map[string]struct{}{
	TokenIdentifier:  {},
	TokenQueueName:   {},
	TokenARNFinalSeg: {},
	TokenECSCluster:  {},
	TokenECSService:  {},
	TokenALBID:       {},
}

// scopeTokens is the set of tokens resolved from the scope (region/accountId);
// valid in both views: and custom:.
var scopeTokens = map[string]struct{}{
	TokenRegion:    {},
	TokenAccountID: {},
}

// ResolvedChart is one validated, template-compiled chart ready to build into a
// query. Dimension values are template strings (literal with {token}); the
// tokens are substituted at BuildBatch time against a row identifier and scope.
type ResolvedChart struct {
	Label      string
	Namespace  string
	Metric     string
	Stat       string
	Period     int32         // 0 = use the range-derived period
	Dimensions []ResolvedDim // ordered for deterministic queries
}

// ResolvedDim is one dimension name paired with its value template.
type ResolvedDim struct {
	Name     string
	Template string
}

// ResolvedView is one merged, validated view: a stable name, an opening range
// rung index into Ranges, and 1..4 resolved charts. It is the unit BuildBatch
// consumes.
type ResolvedView struct {
	Name    string
	RangeIx int
	Charts  []ResolvedChart
}

// Catalog is the resolved metrics catalog: per-type ordered named views plus
// free-standing custom views. It replaces the former package-level map; build
// it once with Resolve and thread it through the cluster Session. Cheap to
// rebuild (~tens of entries), so a future in-app config mutation can re-resolve.
type Catalog struct {
	views  map[string][]ResolvedView // CFN type -> merged views, in merge order
	custom map[string]ResolvedView   // custom view name -> view
}

// HasType reports whether a resource type has at least one resolved view (the
// `M` hotkey gate).
func (c Catalog) HasType(typeName string) bool {
	return len(c.views[typeName]) > 0
}

// ViewsForType returns the merged views for a type in merge order (built-in
// first unless overridden/suppressed), or nil for an uncatalogued type.
func (c Catalog) ViewsForType(typeName string) []ResolvedView {
	return c.views[typeName]
}

// Types returns the catalogued type names with at least one view, sorted
// (test/diagnostic use).
func (c Catalog) Types() []string {
	names := make([]string, 0, len(c.views))
	for t, vs := range c.views {
		if len(vs) > 0 {
			names = append(names, t)
		}
	}
	sort.Strings(names)
	return names
}

// Custom returns a free-standing custom view by name.
func (c Catalog) Custom(name string) (ResolvedView, bool) {
	v, ok := c.custom[name]
	return v, ok
}

// CustomNames returns the configured custom view names, sorted (the :metrics
// usage listing).
func (c Catalog) CustomNames() []string {
	names := make([]string, 0, len(c.custom))
	for n := range c.custom {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

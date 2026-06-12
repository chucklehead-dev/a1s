package metrics

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// GetMetricData is paced through one shared keyed limiter per credential+region
// bucket. The pane issues only one batched call per open/refresh, so a modest
// rate keeps the bucket honest (the documented fetch-pool rate keying) without
// ever throttling normal use.
const (
	MetricRatePerSecond = 5
	MetricBurst         = 1
)

// Component bundles the metrics cluster's state, embedded once in the root
// model: the metrics pane screen and the construction-stable Session. It is
// NEW functionality built to the carve conventions (like streams/sessions),
// not carved out of cmd/a1s.
type Component struct {
	Session Session
	Pane    PaneScreen
}

// Session carries the cluster's construction-stable dependencies.
// MetricLimiter is the single GetMetricData pacing source, keyed per
// credential+region — the pane is handed this pointer, never its own limiter.
// Catalog is the resolved metrics catalog (built-ins merged with the user's
// config section); it is construction-stable in v1 (no in-app config mutation
// re-resolves it yet — cheap to rebuild when that lands).
type Session struct {
	Keys          keys.Map
	Styles        theme.Styles
	MetricLimiter *fetch.KeyedLimiter
	Catalog       Catalog
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys    keys.Map
	Styles  theme.Styles
	Catalog Catalog
}

func New(o Options) Component {
	return Component{
		Pane: NewPaneScreen(),
		Session: Session{
			Keys:          o.Keys,
			Styles:        o.Styles,
			MetricLimiter: fetch.NewKeyedLimiter(MetricRatePerSecond, MetricBurst),
			Catalog:       o.Catalog,
		},
	}
}

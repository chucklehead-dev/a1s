package metrics

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// CallTimeout bounds the single GetMetricData call a pane load issues.
const CallTimeout = 30 * time.Second

// Limiter paces AWS calls per rate key. *fetch.KeyedLimiter implements it;
// tests substitute a recorder.
type Limiter interface {
	Wait(ctx context.Context, key fetch.RateKey) error
}

// LoadSeries issues the one batched GetMetricData call for the pane window and
// returns the series tagged with the pane generation. The getter, limiter, and
// rate key are resolved app-side at open time (origin scope); the gen is
// captured at construction on the Update goroutine.
func LoadSeries(getter awsclient.MetricsGetter, limiter Limiter, rateKey fetch.RateKey, queries []awsclient.MetricQuery, start, end time.Time, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		if limiter != nil {
			if err := limiter.Wait(ctx, rateKey); err != nil {
				return SeriesMsg{Gen: gen, Err: err}
			}
		}
		series, err := getter.GetMetricData(ctx, queries, start, end)
		return SeriesMsg{Gen: gen, Series: series, Err: err}
	}
}

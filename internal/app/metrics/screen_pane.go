package metrics

import (
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// PaneScreen is the metrics overlay: a 2×2 grid of preset sparkline charts for
// one resource row, over a fixed time range stepped with the [/] convention.
// One batched GetMetricData call loads every chart; results are stale-guarded
// by the pane's own generation.
type PaneScreen struct {
	// Target is the resource identifier the charts cover; TypeName its type.
	Target   string
	TypeName string

	// Charts is the resolved preset set; populated on open, values filled on
	// SeriesMsg. Queries is the matching batched query set (positional ids).
	Charts  []Chart
	Queries []awsclient.MetricQuery
	Dropped []string // preset labels dropped because dimensions did not derive

	// Getter / Limiter / RateKey are resolved app-side at open time through
	// the row's origin scope; the pane re-issues them on refresh/range change.
	Getter  awsclient.MetricsGetter
	Limiter Limiter
	RateKey fetch.RateKey

	// Gen stale-guards every async result; bumped on open, refresh,
	// range-change, and close so in-flight loads from a previous pane life
	// are dropped.
	Gen     int
	RangeIx int
	Loading bool
	Err     string

	// Clock is the injected time source for window math; nil = time.Now.
	Clock func() time.Time

	width, height int
}

func NewPaneScreen() PaneScreen {
	return PaneScreen{RangeIx: DefaultRange}
}

func (s *PaneScreen) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now().UTC()
}

// Range is the pane's current time range.
func (s *PaneScreen) Range() TimeRange { return Ranges[s.RangeIx] }

// OpenPane (re)opens the pane over one resource row: fresh generation, the
// catalogued preset set resolved into a batch, and the first window load. The
// caller has already verified the type is catalogued (HasType) and resolved
// the getter through the row's origin scope.
func (c *Component) OpenPane(getter awsclient.MetricsGetter, limiter Limiter, rateKey fetch.RateKey, typeName, identifier string) tea.Cmd {
	s := &c.Pane
	s.Gen++
	s.TypeName = typeName
	s.Target = identifier
	s.Getter = getter
	s.Limiter = limiter
	s.RateKey = rateKey
	s.RangeIx = DefaultRange
	s.Err = ""
	tm, _ := ForType(typeName)
	s.Charts, s.Queries, s.Dropped = BuildBatch(tm, identifier, s.Range())
	if len(s.Queries) == 0 {
		// Every preset's dimensions failed to derive: nothing to query. Show
		// the pane with an explanatory state rather than calling AWS.
		s.Loading = false
		return nil
	}
	s.Loading = true
	return s.loadCmd()
}

// loadCmd issues the batched load for the current window/generation.
func (s *PaneScreen) loadCmd() tea.Cmd {
	start, end := WindowEnding(s.now(), s.Range())
	return LoadSeries(s.Getter, s.Limiter, s.RateKey, s.Queries, start, end, s.Gen)
}

// ClosePane closes the overlay and strands any in-flight load (gen bump).
func (c *Component) ClosePane(h Host) {
	c.Pane.Gen++
	c.Pane.Getter = nil
	h.CloseMetricsOverlay()
}

// Refresh reloads the current window under a new generation, re-anchored to
// now (rebuilding queries so a range change is already reflected).
func (c *Component) Refresh(h Host) tea.Cmd {
	s := &c.Pane
	if s.Getter == nil || len(s.Queries) == 0 {
		return nil
	}
	s.Gen++
	s.Err = ""
	s.Loading = true
	for i := range s.Charts {
		s.Charts[i].Loaded = false
		s.Charts[i].Values = nil
	}
	return tea.Batch(h.SetBusy(true), s.loadCmd())
}

// HandleSeries applies the one batched result: gen-guarded, it folds the
// returned series into the chart set by query id.
func (c *Component) HandleSeries(h Host, msg SeriesMsg) tea.Cmd {
	s := &c.Pane
	if msg.Gen != s.Gen {
		return nil
	}
	s.Loading = false
	if msg.Err != nil {
		s.Err = awserror.Format(msg.Err)
		return h.SetBusy(false)
	}
	s.Charts = ApplySeries(s.Charts, msg.Series)
	return h.SetBusy(false)
}

// shiftRange widens (+1) or narrows (-1) the time range, rebuilds the batch
// for the new period, and reloads.
func (c *Component) shiftRange(h Host, delta int) tea.Cmd {
	s := &c.Pane
	next := ClampRange(s.RangeIx + delta)
	if next == s.RangeIx {
		return nil
	}
	s.RangeIx = next
	tm, _ := ForType(s.TypeName)
	s.Charts, s.Queries, s.Dropped = BuildBatch(tm, s.Target, s.Range())
	return c.Refresh(h)
}

// Pane-local help-only bindings (handled below, not in the global Map).
var (
	RefreshKey = key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	)
	RangeKey = key.NewBinding(
		key.WithKeys("[", "]"),
		key.WithHelp("[/]", "range"),
	)
)

// UpdatePane drives the pane. Esc closes it; [/] step the range; r refreshes.
func (c *Component) UpdatePane(h Host, msg tea.Msg) tea.Cmd {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if key.Matches(keyMsg, c.Session.Keys.Refresh) || key.Matches(keyMsg, RefreshKey) {
		return c.Refresh(h)
	}
	switch keyMsg.String() {
	case "[":
		return c.shiftRange(h, 1) // wider range
	case "]":
		return c.shiftRange(h, -1) // narrower range
	case "esc":
		c.ClosePane(h)
		return nil
	}
	return nil
}

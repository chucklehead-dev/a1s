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
	// Target is the resource identifier the charts cover (a row identifier for a
	// type view, the view name for a custom view); TypeName its type ("" for a
	// custom view).
	Target   string
	TypeName string

	// Views is the merged view set the pane cycles through (a type's views, or a
	// single custom view); ViewIx is the visible one. Scope carries the token
	// values ({region}/{accountId}) resolved at open time.
	Views  []ResolvedView
	ViewIx int
	Scope  ScopeTokens

	// Charts is the resolved chart set for the visible view; populated on open,
	// values filled on SeriesMsg. Queries is the matching batched query set
	// (positional ids).
	Charts  []Chart
	Queries []awsclient.MetricQuery
	Dropped []string // chart labels dropped because dimensions did not resolve

	// Getter / Limiter / RateKey are resolved app-side at open time through
	// the row's origin scope; the pane re-issues them on refresh/range change.
	Getter  awsclient.MetricsGetter
	Limiter Limiter
	RateKey fetch.RateKey

	// Gen stale-guards every async result; bumped on open, refresh,
	// range-change, view-cycle, and close so in-flight loads from a previous
	// pane life are dropped.
	Gen     int
	RangeIx int
	Loading bool
	Err     string

	// Clock is the injected time source for window math; nil = time.Now.
	Clock func() time.Time

	// identifier is the value row tokens substitute against; held separately
	// from Target because a custom view's Target is its name, not a row.
	identifier string

	width, height int
}

// view returns the currently visible resolved view, or a zero view when the
// pane has none (an uncatalogued open guarded out before reaching here).
func (s *PaneScreen) view() ResolvedView {
	if s.ViewIx < 0 || s.ViewIx >= len(s.Views) {
		return ResolvedView{}
	}
	return s.Views[s.ViewIx]
}

// CurrentView returns the currently visible resolved view (test/diagnostic
// accessor; the field set is exported but the visible-view selection is not).
func (s *PaneScreen) CurrentView() ResolvedView { return s.view() }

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

// OpenParams bundles the app-side inputs for opening the pane: the resolved
// getter/limiter/rate-key (through the row's or active scope), the merged view
// set, the open target (a row identifier for type views, the view name for
// custom views; "" derivation tokens are the same either way), the type name
// (empty for a custom view), and the scope token values.
type OpenParams struct {
	Getter     awsclient.MetricsGetter
	Limiter    Limiter
	RateKey    fetch.RateKey
	Views      []ResolvedView
	Target     string
	Identifier string // the value row tokens derive from ("" for custom views)
	TypeName   string
	Scope      ScopeTokens
}

// OpenPane (re)opens the pane: fresh generation, the first view's charts
// resolved into a batch, and the first window load. The caller has already
// verified there is ≥1 view and resolved the getter through the appropriate
// scope. With multiple views the pane opens on the first and cycles with
// tab/shift+tab.
func (c *Component) OpenPane(p OpenParams) tea.Cmd {
	s := &c.Pane
	s.Gen++
	s.TypeName = p.TypeName
	s.Target = p.Target
	s.Getter = p.Getter
	s.Limiter = p.Limiter
	s.RateKey = p.RateKey
	s.Views = p.Views
	s.ViewIx = 0
	s.Scope = p.Scope
	s.identifier = p.Identifier
	s.Err = ""
	return s.buildAndLoad(s.view().RangeIx)
}

// buildAndLoad rebuilds the visible view's batch at the given opening range and
// issues the first load (or shows the no-data state when nothing resolves).
func (s *PaneScreen) buildAndLoad(rangeIx int) tea.Cmd {
	s.RangeIx = ClampRange(rangeIx)
	s.Charts, s.Queries, s.Dropped = BuildBatch(s.view(), s.identifier, s.Scope, s.Range())
	if len(s.Queries) == 0 {
		// Every chart's dimensions failed to resolve: nothing to query. Show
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
	s.Charts, s.Queries, s.Dropped = BuildBatch(s.view(), s.identifier, s.Scope, s.Range())
	return c.Refresh(h)
}

// cycleView moves to the next (+1) / previous (-1) view in the merged list,
// wrapping, and rebuilds the batch at the new view's opening range under a fresh
// generation — exactly like a range change. A single-view pane is a no-op (tab
// cycles nothing). The visible view loads only its own batch (one call), so the
// one-batched-call invariant survives cycling.
func (c *Component) cycleView(h Host, delta int) tea.Cmd {
	s := &c.Pane
	n := len(s.Views)
	if n <= 1 {
		return nil
	}
	s.ViewIx = ((s.ViewIx+delta)%n + n) % n
	s.Gen++
	s.Err = ""
	if load := s.buildAndLoad(s.view().RangeIx); load != nil {
		return tea.Batch(h.SetBusy(true), load)
	}
	// The new view's charts all dropped: show the no-data state, no call.
	return nil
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
	CycleViewKey = key.NewBinding(
		key.WithKeys("tab", "shift+tab"),
		key.WithHelp("tab", "view"),
	)
)

// UpdatePane drives the pane. Esc closes it; [/] step the range; r refreshes;
// tab/shift+tab cycle a type's views (no-op with one view).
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
	case "tab":
		return c.cycleView(h, 1)
	case "shift+tab":
		return c.cycleView(h, -1)
	case "esc":
		c.ClosePane(h)
		return nil
	}
	return nil
}

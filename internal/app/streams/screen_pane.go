package streams

import (
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// PaneScreen is the k9s-logs-style event-stream overlay: a time-ordered
// table (Timestamp | Actor | Summary) over one Source, with follow mode for
// followable sources, manual refresh, window narrowing, and an in-pane
// detail peek (enter) that renders the event's raw document through the
// YAML machinery.
type PaneScreen struct {
	Tbl    table.Model
	Events []StreamEvent
	Source Source
	Kind   Kind
	Target string // log group / resource identifier / scope label

	// Gen stale-guards every async result; bumped on open, refresh, and
	// close so in-flight loads from a previous pane life are dropped.
	Gen     int
	Preset  int // index into WindowPresets
	Window  Window
	Loading bool
	Follow  bool
	// FollowDelay is the last armed follow-poll delay (backoff state).
	FollowDelay time.Duration
	Err         string

	// PeekIndex is the Events index shown in the peek viewport; -1 = table.
	PeekIndex int
	peekVP    viewport.Model

	// Server-side filter: Pattern is the committed CloudWatch filter
	// pattern; FilterEntry renders the prompt in place of the header line.
	Pattern     string
	FilterEntry bool
	filter      tuiprompt.Model

	// SaveEntry renders the inline save-path prompt (ctrl+s) in place of the
	// header line; savePrompt owns its input.
	SaveEntry  bool
	savePrompt tuiprompt.Model

	// Tail is the open live tail session (logs follow with a wired Tailer);
	// nil while following by poll or not following.
	Tail awsclient.LiveTailSession

	// Columns is the selected event-column id set for trail-shaped tables,
	// in display order (catalog default until the operator picks). Session-
	// scoped: reseeds to DefaultEventColumnIDs on each trail open. Empty for
	// non-trail kinds (logs stay two-column; kinesis/sfn keep their fixed
	// layout). Config persistence is a documented follow-up.
	Columns []string
	cols    EventColumnPicker

	// Clock is the injected time source for window math; nil = time.Now.
	Clock func() time.Time

	width, height int
}

func NewPaneScreen() PaneScreen {
	t := table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles()))
	return PaneScreen{Tbl: t, PeekIndex: -1, peekVP: viewport.New(), filter: tuiprompt.New(), savePrompt: tuiprompt.New(), cols: newEventColumnPicker()}
}

// PickingColumns reports whether the pane-local column picker is open.
func (s *PaneScreen) PickingColumns() bool { return s.cols.Active() }

// trailShaped reports whether the pane carries a trail-shaped table that the
// column picker applies to (the `H` history pane and the `:changes` watch
// feed). Logs, kinesis, and sfn keep their fixed layouts.
func (s *PaneScreen) trailShaped() bool { return s.Kind == KindTrail }

func (s *PaneScreen) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now().UTC()
}

// Peeking reports whether the detail peek is open over the table.
func (s *PaneScreen) Peeking() bool { return s.PeekIndex >= 0 }

// OpenPane (re)opens the pane over src: fresh generation, default window
// preset for the source kind, and the first window load.
func (c *Component) OpenPane(kind Kind, src Source, target string) tea.Cmd {
	s := &c.Pane
	s.Gen++
	s.Source = src
	s.Kind = kind
	s.Target = target
	s.closeTail()
	s.Events = nil
	s.Err = ""
	s.Loading = true
	s.Follow = false
	s.FollowDelay = 0
	s.PeekIndex = -1
	s.Pattern = ""
	s.FilterEntry = false
	s.filter.SetValue("")
	s.filter.Blur()
	s.SaveEntry = false
	s.savePrompt.SetValue("")
	s.savePrompt.Blur()
	s.Preset = DefaultLogsPreset
	s.Columns = nil
	if kind == KindTrail {
		s.Preset = DefaultTrailPreset
		// Seed the trail-shaped table with the catalog default selection.
		// Session-scoped: reseeds on each open (config persistence is a
		// documented follow-up).
		s.Columns = DefaultEventColumnIDs()
	}
	if kind == KindStack || kind == KindAlarms {
		// Stack events and alarm transitions are sparse, history-shaped
		// records like trail events: open at the wider default window.
		s.Preset = DefaultTrailPreset
	}
	s.cols.close()
	s.Window = WindowEnding(s.now(), WindowPresets[s.Preset])
	s.rebuildRows()
	s.Tbl.SetCursor(0)
	// Kinesis is a continuous follow-by-poll source: seed with Follow=true so
	// the re-arm fires immediately after the first Fetch returns the cursor.
	if kind == KindKinesis {
		s.Follow = true
	}
	return LoadEvents(src, s.Gen, s.Window, nil, false)
}

// ClosePane closes the overlay and strands any in-flight loads (gen bump).
func (c *Component) ClosePane(h Host) {
	c.Pane.Gen++
	c.Pane.closeTail()
	c.Pane.Source = nil
	c.Pane.Follow = false
	h.CloseStreamOverlay()
}

// closeTail shuts the live tail session down (idempotent). Every path that
// invalidates the pane generation or stops following must call it so the
// stream and its pump goroutine never outlive their consumer.
func (s *PaneScreen) closeTail() {
	if s.Tail != nil {
		s.Tail.Close()
		s.Tail = nil
	}
}

// Refresh reloads the current window from scratch under a new generation,
// re-anchored to now. Follow state is preserved; its backoff resets.
func (c *Component) Refresh(h Host) tea.Cmd {
	s := &c.Pane
	if s.Source == nil {
		return nil
	}
	s.Gen++
	s.closeTail()
	if f, ok := s.Source.(Filterable); ok {
		s.Source = f.WithPattern(s.Pattern)
	}
	s.Events = nil
	s.Err = ""
	s.Loading = true
	s.FollowDelay = 0
	s.PeekIndex = -1
	s.Window = WindowEnding(s.now(), WindowPresets[s.Preset])
	s.rebuildRows()
	return tea.Batch(h.SetBusy(true), LoadEvents(s.Source, s.Gen, s.Window, nil, false))
}

// HandleEvents applies one fetched page: gen-guarded merge, cursor chaining
// within the window, and follow re-arming with backoff once the window is
// fully read.
func (c *Component) HandleEvents(h Host, msg EventsMsg) tea.Cmd {
	s := &c.Pane
	if msg.Gen != s.Gen || s.Source == nil {
		return nil
	}
	if msg.Err != nil {
		s.Loading = false
		s.Follow = false
		s.closeTail()
		s.Err = awserror.Format(msg.Err)
		return h.SetBusy(false)
	}
	before := len(s.Events)
	s.Events = MergeEvents(s.Events, msg.Events)
	gotNew := len(s.Events) > before
	if msg.Follow && msg.Window.End.After(s.Window.End) {
		// A follow poll extends the live window's forward edge.
		s.Window.End = msg.Window.End
	}
	s.rebuildRows()
	if msg.Cursor != nil {
		// More pages in this window: keep the loading state and chain.
		return LoadEvents(s.Source, s.Gen, msg.Window, msg.Cursor, msg.Follow)
	}
	s.Loading = false
	cmd := h.SetBusy(false)
	if s.Follow && s.Tail == nil {
		// Following without a live session (poll mode, or a refresh closed
		// the previous tail): re-arm — preferring a fresh tail dial.
		if tail, ok := tailOpener(s.Source); ok {
			return tea.Batch(cmd, StartTail(tail, s.Gen))
		}
		s.FollowDelay = NextFollowDelay(s.FollowDelay, gotNew)
		return tea.Batch(cmd, FollowTick(s.Gen, s.FollowDelay))
	}
	return cmd
}

// tailOpener resolves the source's live tail extension, if wired.
func tailOpener(src Source) (TailOpener, bool) {
	t, ok := src.(TailOpener)
	if !ok || !t.CanTail() {
		return nil, false
	}
	return t, true
}

// HandleFollowTick polls forward from the window's live edge. Quiet: follow
// polls do not arm the global spinner.
func (c *Component) HandleFollowTick(msg FollowTickMsg) tea.Cmd {
	s := &c.Pane
	if msg.Gen != s.Gen || !s.Follow || s.Loading || s.Source == nil {
		return nil
	}
	now := s.now()
	if !now.After(s.Window.End) {
		// Injected clocks can stand still; skip a zero-width poll.
		return FollowTick(s.Gen, s.FollowDelay)
	}
	forward := Window{Start: s.Window.End, End: now}
	s.Loading = true
	return LoadEvents(s.Source, s.Gen, forward, nil, true)
}

// ToggleFollow flips follow mode (followable sources only). Enabling dials
// a live tail session when the source has one wired, else kicks an
// immediate forward poll; disabling closes the tail and strands any pending
// poll tick on the follow flag.
func (c *Component) ToggleFollow() tea.Cmd {
	s := &c.Pane
	if s.Source == nil || !s.Source.CanFollow() {
		return nil
	}
	s.Follow = !s.Follow
	if !s.Follow {
		s.closeTail()
		return nil
	}
	if tail, ok := tailOpener(s.Source); ok {
		return StartTail(tail, s.Gen)
	}
	s.FollowDelay = FollowBaseDelay
	return c.HandleFollowTick(FollowTickMsg{Gen: s.Gen})
}

// HandleTailStarted installs a dialed live tail session. A dial failure
// falls back to the documented polling follow path with a status note; a
// session landing after the pane moved on (gen bump / follow off) is closed
// immediately so the stream never leaks.
func (c *Component) HandleTailStarted(h Host, msg TailStartedMsg) tea.Cmd {
	s := &c.Pane
	if msg.Gen != s.Gen || !s.Follow {
		if msg.Session != nil {
			msg.Session.Close()
		}
		return nil
	}
	if msg.Err != nil || msg.Session == nil {
		h.SetStatus("live tail unavailable; following by poll")
		s.FollowDelay = FollowBaseDelay
		return c.HandleFollowTick(FollowTickMsg{Gen: s.Gen})
	}
	s.closeTail()
	s.Tail = msg.Session
	return WaitForTail(msg.Session, s.Gen)
}

// HandleTailEvents merges one live-tail batch and re-arms the waiter. A
// terminal error or stream end drops back to polling follow while the
// operator still wants to follow.
func (c *Component) HandleTailEvents(h Host, msg TailEventsMsg) tea.Cmd {
	s := &c.Pane
	if msg.Gen != s.Gen || s.Tail == nil {
		return nil // stale: the session was already closed by its owner
	}
	if msg.Err != nil || msg.Closed {
		s.closeTail()
		if !s.Follow {
			return nil
		}
		if msg.Err != nil {
			h.SetStatus("live tail ended (" + awserror.Format(msg.Err) + "); following by poll")
		}
		s.FollowDelay = FollowBaseDelay
		return c.HandleFollowTick(FollowTickMsg{Gen: s.Gen})
	}
	if len(msg.Events) > 0 {
		s.Events = MergeEvents(s.Events, msg.Events)
		if last := s.Events[len(s.Events)-1].Timestamp; last.After(s.Window.End) {
			s.Window.End = last
		}
		s.rebuildRows()
	}
	return WaitForTail(s.Tail, s.Gen)
}

// shiftPreset widens (+1) or narrows (-1) the time range and reloads.
func (c *Component) shiftPreset(h Host, delta int) tea.Cmd {
	s := &c.Pane
	next := ClampPreset(s.Preset + delta)
	if next == s.Preset {
		return nil
	}
	s.Preset = next
	return c.Refresh(h)
}

// Pane-local help-only bindings (handled below, not in the global Map).
var (
	FollowKey = key.NewBinding(
		key.WithKeys("f"),
		key.WithHelp("f", "follow"),
	)
	RefreshKey = key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	)
	RangeKey = key.NewBinding(
		key.WithKeys("[", "]"),
		key.WithHelp("[/]", "range"),
	)
	PeekKey = key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "peek"),
	)
	FilterKey = key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "filter"),
	)
)

// UpdatePane drives the pane. Esc steps the peek back to the table, then
// closes the pane.
func (c *Component) UpdatePane(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Pane
	if s.cols.Active() {
		return c.updateColumnPicker(msg)
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return s.updateBody(msg)
	}
	if s.FilterEntry {
		return c.updateFilterEntry(h, keyMsg)
	}
	if s.SaveEntry {
		return c.updateSaveEntry(h, keyMsg)
	}
	// ctrl+s saves the visible events (or the selected Kinesis record body) to
	// a file — a read action, never read-only-gated. The rebindable Save
	// binding (default ctrl+s) is the universal save hotkey (design rule A1).
	if key.Matches(keyMsg, c.Session.Keys.Save) {
		if cmd := s.openSaveEntry(); cmd != nil {
			return cmd
		}
		h.SetStatus("⚠ nothing to save")
		return nil
	}
	// `c` opens the pane-local column picker on trail-shaped tables, sourced
	// from the rebindable Columns binding on the pane's Session.
	if s.trailShaped() && key.Matches(keyMsg, c.Session.Keys.Columns) {
		s.cols.Open(s.Columns)
		return nil
	}
	if s.Peeking() {
		if keyMsg.String() == "esc" {
			s.PeekIndex = -1
			return nil
		}
		var cmd tea.Cmd
		s.peekVP, cmd = s.peekVP.Update(msg)
		return cmd
	}
	// `r` matches the pane-local refresh; a rebound global refresh works too.
	if key.Matches(keyMsg, c.Session.Keys.Refresh) || key.Matches(keyMsg, RefreshKey) {
		return c.Refresh(h)
	}
	switch keyMsg.String() {
	case "f":
		return c.ToggleFollow()
	case "/":
		return s.openFilterEntry()
	case "[":
		return c.shiftPreset(h, 1) // wider range
	case "]":
		return c.shiftPreset(h, -1) // narrower range
	case "enter":
		return s.openPeek()
	case "esc":
		c.ClosePane(h)
		return nil
	}
	return s.updateBody(msg)
}

func (s *PaneScreen) updateBody(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	s.Tbl, cmd = s.Tbl.Update(msg)
	return cmd
}

// openPeek shows the selected event's raw document in the peek viewport.
func (s *PaneScreen) openPeek() tea.Cmd {
	i := s.Tbl.Cursor()
	if i < 0 || i >= len(s.Events) {
		return nil
	}
	s.PeekIndex = i
	s.peekVP.SetContent(peekContent(s.Events[i]))
	s.peekVP.GotoTop()
	return nil
}

// openFilterEntry opens the server-side filter prompt (Filterable sources
// only), seeded with the committed pattern.
func (s *PaneScreen) openFilterEntry() tea.Cmd {
	if _, ok := s.Source.(Filterable); !ok {
		return nil
	}
	s.FilterEntry = true
	s.filter.SetValue(s.Pattern)
	return s.filter.Focus()
}

// updateFilterEntry drives the filter prompt: enter commits the pattern and
// reloads server-side; esc cancels, keeping the committed pattern.
func (c *Component) updateFilterEntry(h Host, msg tea.KeyPressMsg) tea.Cmd {
	s := &c.Pane
	event, cmd := s.filter.Update(msg)
	switch event.Kind {
	case tuiprompt.EventSubmit:
		s.FilterEntry = false
		s.filter.Blur()
		s.Pattern = event.Text
		return tea.Batch(cmd, c.Refresh(h))
	case tuiprompt.EventCancel:
		s.FilterEntry = false
		s.filter.Blur()
		return cmd
	}
	return cmd
}

// updateColumnPicker drives the pane-local column picker: enter applies the
// chosen column set (the table re-renders), esc discards. Both dismiss the
// overlay back to the table.
func (c *Component) updateColumnPicker(msg tea.Msg) tea.Cmd {
	s := &c.Pane
	applied, ids, _ := s.cols.update(msg)
	if applied {
		s.Columns = ids
		s.rebuildRows()
	}
	return nil
}

// FilterFocused reports whether the filter prompt captures text entry (the
// overlay registry's filterActive: global single-char keys must reach it).
func (s *PaneScreen) FilterFocused() bool {
	return s.FilterEntry && s.filter.Focused()
}

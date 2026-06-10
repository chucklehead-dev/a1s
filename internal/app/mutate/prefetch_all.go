package mutate

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// BeginPrefetchAll starts the prefetch-everything flow from the resource
// list, pausing on the bulk warning when the loaded set meets the threshold.
// The caller (the app-side key wrapper) has already closed any open overlay —
// conditionally, so an overlay-free press never touches the spinner.
func (c *Component) BeginPrefetchAll(h Host) tea.Cmd {
	if h.BodySurface() != BodyList {
		h.SetStatus("⚠ prefetch-all applies to the resource list")
		return nil
	}
	if c.shouldWarnPrefetchAll(h) {
		return c.openPrefetchWarning(h)
	}
	return c.StartPrefetchAll(h)
}

// openPrefetchWarning seeds and shows the bulk-warning overlay.
func (c *Component) openPrefetchWarning(h Host) tea.Cmd {
	cfg := c.Session.BulkWarnings
	c.PrefetchWarn.dismissed = cfg.DismissedDefault
	c.PrefetchWarn.threshold = cfg.InitialThreshold
	c.PrefetchWarn.count = len(h.Browse().List.IDs)
	h.OpenOverlay(OverlayPrefetchWarning)
	h.SetStatus("")
	return nil
}

func (c *Component) shouldWarnPrefetchAll(h Host) bool {
	cfg := c.Session.BulkWarnings
	if cfg.DismissedDefault {
		return false
	}
	return len(h.Browse().List.IDs) >= cfg.InitialThreshold
}

// StartPrefetchAll arms full page-filling (single-scope) and queues detail
// fetches for every loaded row.
func (c *Component) StartPrefetchAll(h Host) tea.Cmd {
	list := &h.Browse().List
	group := h.Snapshot().Scope.GroupID != ""
	list.FillAll = !group
	details := list.EnsureAllDetails(h)
	// Arm-only: keep the spinner if it is already on, or turn it on when the
	// fetcher has work; never turn it off here.
	if sess := h.Session(); sess.Fetch != nil && !sess.Fetch.Idle() {
		_ = h.SetBusy(true)
	}
	var more tea.Cmd
	if !group {
		more = list.MaybeFillPages(h)
	}
	if more == nil {
		if !group && list.NextToken != nil {
			h.SetStatus("prefetch will continue after the current page load")
		} else if len(list.IDs) == 0 {
			list.FillAll = false
			h.SetStatus("no loaded resources to prefetch")
		} else {
			list.FillAll = false
			h.SetStatus("prefetch queued for " + Pluralize(len(list.IDs), "loaded row"))
		}
		return details
	}
	h.SetStatus("prefetching all resource pages")
	return tea.Batch(details, more)
}

// PrefetchWarningScreen is the bulk-warning pause before a large prefetch.
type PrefetchWarningScreen struct {
	dismissed bool
	threshold int
	count     int
	width     int
}

// Dismissed reports the batch-scoped dismiss toggle (whole-model tests).
func (s *PrefetchWarningScreen) Dismissed() bool { return s.dismissed }

func (s *PrefetchWarningScreen) SetSize(w, h int) {
	s.width = w
}

// UpdatePrefetchWarning drives the warning overlay. It lives on Component
// because enter hands off to StartPrefetchAll.
func (c *Component) UpdatePrefetchWarning(h Host, msg tea.Msg) tea.Cmd {
	s := &c.PrefetchWarn
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			h.OpenOverlay(OverlayNone)
			return c.StartPrefetchAll(h)
		case " ", "space":
			s.dismissed = !s.dismissed
			return nil
		case "esc":
			h.CloseOverlay()
			h.SetStatus("prefetch cancelled")
			return nil
		}
		if km.Key().Code == tea.KeySpace {
			s.dismissed = !s.dismissed
		}
	}
	return nil
}

func (s *PrefetchWarningScreen) View(h Host) string {
	st := h.Session().Styles
	checked := " "
	if s.dismissed {
		checked = "x"
	}
	lines := []string{
		st.Accent.Render("Large Prefetch"),
		"",
		fmt.Sprintf("%s meets warning threshold %d", Pluralize(s.count, "loaded row"), s.threshold),
		"",
		fmt.Sprintf("[%s] dismiss further warnings for this batch", checked),
		"",
		st.Dim.Render("enter continue | space toggle | esc cancel"),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *PrefetchWarningScreen) HelpBindings(h Host) []key.Binding {
	km := h.Session().Keys
	return []key.Binding{
		km.Select,
		key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "toggle")),
		km.Back,
	}
}

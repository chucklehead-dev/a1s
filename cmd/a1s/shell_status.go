package main

import (
	"fmt"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
)

// shellBreadcrumbs derives the crumb trail from m.state + m.overlay + the
// peek stack on every frame — crumbs are never stored (the load-bearing
// "no third stored breadcrumb" rule in docs/ARCHITECTURE.md).
func (m model) shellBreadcrumbs() string {
	parts := []string{}
	resourceCrumbs := m.aws != nil && m.aws.typeName != "" && (m.state == screenResourceList || m.state == screenResourceDetail)
	// Related/peek crumbs are TRAILING (rendered after the type crumb below),
	// like save/export's.
	trailingOverlay := m.overlay == overlaySaveExport || m.overlay == overlayRelated || m.overlay == overlayPeek
	switch m.state {
	case screenContextTable:
		parts = append(parts, m.breadcrumbBox(m.contexts.Table.Title()))
	}
	if m.overlay != overlayNone && !(trailingOverlay && resourceCrumbs) {
		if m.overlay != overlayTypePalette && m.overlay != overlayResourceFilter {
			parts = append(parts, m.breadcrumbBox(overlayLabel(m.overlay)))
		}
	}
	if resourceCrumbs {
		parts = append(parts, m.breadcrumbBox(m.aws.typeName))
		switch {
		case len(m.peeks) > 0:
			// An open peek chain: <peek> replaces <related> (which replaced
			// <yaml>), and the rightmost crumb names the TOP of the stack —
			// chained peeks REPLACE that crumb rather than extending the
			// trail (depth renders in the peek body's own "peek N · type"
			// line). A chained related modal appends its crumb to the right.
			parts = append(parts, m.breadcrumbBox(overlayLabel(overlayPeek)), m.breadcrumbBox(m.peekCrumbLabel()))
			if m.overlay == overlayRelated {
				parts = append(parts, m.breadcrumbBox(overlayLabel(overlayRelated)))
			}
		case m.overlay == overlayRelated:
			// The related modal's crumb replaces the detail's <yaml>.
			parts = append(parts, m.breadcrumbBox(overlayLabel(overlayRelated)))
		case m.state == screenResourceDetail:
			parts = append(parts, m.breadcrumbBox("yaml"))
		}
		if m.overlay == overlaySaveExport {
			parts = append(parts, m.breadcrumbBox(overlayLabel(m.overlay)))
		}
	}
	return strings.Join(parts, "  ")
}

// peekCrumbLabel names the top of the peek stack for the rightmost crumb:
// the peeked resource type's command alias when one is configured, else the
// full type name.
func (m model) peekCrumbLabel() string {
	top := m.peekTop()
	if top == nil {
		return ""
	}
	if alias := m.resourceTypeAliasFor(top.typeName); alias != "" {
		return alias
	}
	return top.typeName
}

// resourceTypeAliasFor reverse-resolves a type name through the validated
// alias index, picking the alphabetically-first alias for determinism.
func (m model) resourceTypeAliasFor(typeName string) string {
	best := ""
	for alias, t := range m.contexts.Index.ResourceTypeAliases {
		if t == typeName && (best == "" || alias < best) {
			best = alias
		}
	}
	return best
}

func (m model) breadcrumbBox(label string) string {
	if label == "" {
		return ""
	}
	return m.styles.Crumb.Render("<" + label + ">")
}

func (m model) shellActivity() string {
	status := m.loadingStatusText()
	if status == "" {
		// Quiet shell: the scope change watch's badge takes the activity
		// slot ("● N changes" — see :changes). Loading text always wins.
		if badge := m.streams.WatchBadge(); badge != "" {
			return m.styles.Dim.Render(badge)
		}
		return ""
	}
	if m.spinnerActive {
		if spin := strings.TrimSpace(m.spinner.View()); spin != "" {
			status = spin + " " + status
		}
	}
	return m.styles.Dim.Render(status)
}

func (m model) loadingStatusText() string {
	if m.state == screenContextTable {
		if status := m.contexts.TableActivityText(); status != "" {
			return status
		}
	}
	if m.state == screenResourceList && m.browse.List.Loading {
		loaded := len(m.browse.List.IDs)
		if m.groupBrowse.pageLoads > 0 {
			return fmt.Sprintf("listing resources: %d pending, %d loaded", m.groupBrowse.pageLoads, loaded)
		}
		return fmt.Sprintf("listing resources: 1 pending, %d loaded", loaded)
	}
	if m.fetch != nil && !m.fetch.Idle() {
		counts := m.fetch.InFlightCounts()
		total := counts.Background + counts.Priority
		if counts.Priority > 0 {
			return fmt.Sprintf("fetching details: %d active, %d priority", total, counts.Priority)
		}
		return fmt.Sprintf("fetching details: %d active", total)
	}
	if len(m.mutate.DeleteBatch.InFlight) > 0 {
		// The shared row batch: "deleting" or "tagging" per the batch's op.
		return fmt.Sprintf("%s %d resource(s)", m.mutate.DeleteBatch.Op.Verbing(), len(m.mutate.DeleteBatch.InFlight))
	}
	if m.mutate.ExportJobActive() {
		return "exporting"
	}
	return ""
}

// shellToast collapses m.status to a single line: AWS SDK error strings (set by
// the errMsg handler) can be long and can embed newlines, and frame heights are
// fixed contracts (see bodyHeight), so a multi-line status would push the body
// out of the AltScreen frame.
func (m model) shellToast() string {
	return strings.TrimSpace(strings.ReplaceAll(m.status, "\n", " "))
}

func (m model) shellFooter() string {
	helpView := m.help.View(m.helpKeyMap())
	helpView = strings.Join(strings.Fields(strings.ReplaceAll(helpView, "\n", " ")), " ")
	if helpView == "" {
		helpView = "Use ':' for command mode, '?' for help."
	}
	return helpView
}

// helpKeyMap returns the help.KeyMap the footer renders. The help is
// context-sensitive: it renders the active screen/overlay's live bindings
// rather than the global keyMap superset, so e.g. the SSO-config and
// device-auth screens do not advertise a/g/s/c hotkeys that handleGlobalKeys
// gates to no-ops there. Screens with an explicit
// help layout can keep stable navigation/global table help in the footer while
// the header carries context-specific actions. Screens without a layout fall
// back to their legacy helpBindings split by activeHelpLayout.
func (m model) helpKeyMap() help.KeyMap {
	layout := m.activeHelpLayout()
	if layout.Footer == nil {
		return m.browse.Session.Keys
	}
	return appkeys.BindingHelp(append(append([]key.Binding{}, layout.Footer...), m.browse.Session.Keys.Help))
}

func (m model) activeHelpLayout() helpLayout {
	c := m.activeController()
	if c == nil {
		return helpLayout{Footer: nil}
	}
	if provider, ok := c.(helpLayoutController); ok {
		return provider.helpLayout(&m)
	}
	b := c.helpBindings(&m)
	if b == nil {
		return helpLayout{Footer: nil}
	}
	return helpLayout{
		Header: headerHelpBindings(b),
		Footer: b,
	}
}

func headerHelpBindings(bindings []key.Binding) []key.Binding {
	out := make([]key.Binding, 0, len(bindings))
	for _, b := range bindings {
		h := b.Help()
		if h.Key == "" || h.Desc == "" || headerActionSkipped(h.Desc) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// activeController returns the controller backing the active overlay (if one is
// open) or the active screen, mirroring activeBody's resolution. nil when neither
// is registered. It binds the accessor to the value receiver m so callers reading
// it (helpKeyMap) see the rendered copy's state, not a captured instance.
func (m model) activeController() screenController {
	if m.overlay != overlayNone {
		if e, ok := overlayRegistry[m.overlay]; ok {
			return e.get(&m)
		}
	}
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(&m)
	}
	return nil
}

// ansiTruncate cuts a (possibly styled) line to width cells, best-effort.
func ansiTruncate(s string, width int) string { return theme.Truncate(s, width) }

func clearLinesToEnd(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = line + "\x1b[K"
	}
	return strings.Join(lines, "\n")
}

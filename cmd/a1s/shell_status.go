package main

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m model) shellBreadcrumbs() string {
	parts := []string{}
	resourceCrumbs := m.aws != nil && m.aws.typeName != "" && (m.state == screenResourceList || m.state == screenResourceDetail)
	switch m.state {
	case screenDeviceAuth:
		parts = append(parts, breadcrumbBox("auth"))
	case screenContextTable:
		parts = append(parts, breadcrumbBox(m.contextTable.title()))
	}
	if m.overlay != overlayNone && !(m.overlay == overlaySaveExport && resourceCrumbs) {
		if m.overlay != overlayTypePalette && m.overlay != overlayResourceFilter {
			parts = append(parts, breadcrumbBox(overlayLabel(m.overlay)))
		}
	}
	if resourceCrumbs {
		parts = append(parts, breadcrumbBox(m.aws.typeName))
		if m.state == screenResourceDetail {
			parts = append(parts, breadcrumbBox("yaml"))
		}
		if m.overlay == overlaySaveExport {
			parts = append(parts, breadcrumbBox(overlayLabel(m.overlay)))
		}
	}
	return strings.Join(parts, "  ")
}

func breadcrumbBox(label string) string {
	if label == "" {
		return ""
	}
	return crumbStyle.Render("<" + label + ">")
}

func (m model) shellActivity() string {
	status := m.loadingStatusText()
	if status == "" {
		return ""
	}
	if m.spinnerActive {
		if spin := strings.TrimSpace(m.spinner.View()); spin != "" {
			status = spin + " " + status
		}
	}
	return dimStyle.Render(status)
}

func (m model) loadingStatusText() string {
	if m.state == screenContextTable {
		if status := m.contextTable.loadingStatusText(); status != "" {
			return status
		}
	}
	if m.state == screenResourceList && m.resourceList.loading {
		loaded := len(m.resourceList.ids)
		if m.groupPageLoads > 0 {
			return fmt.Sprintf("listing resources: %d pending, %d loaded", m.groupPageLoads, loaded)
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
	if len(m.deleteBatch.InFlight) > 0 {
		return fmt.Sprintf("deleting %d resource(s)", len(m.deleteBatch.InFlight))
	}
	if m.saveExport.job.active {
		return "exporting"
	}
	return ""
}

func (s contextTableScreen) loadingStatusText() string {
	switch s.mode {
	case contextTableModeA1SSSOAccountRoles:
		if !s.ssoRoleFlow.load.Active() {
			return ""
		}
		status := s.ssoRoleFlow.load.Summary("SSO roles")
		accountsKnown := s.ssoRoleFlow.accountsKnown
		accountsDone := s.ssoRoleFlow.accountsDone
		if accountsDone > accountsKnown {
			accountsDone = accountsKnown
		}
		if accountsKnown > 0 {
			status += fmt.Sprintf(", accounts %d/%d", accountsDone, accountsKnown)
		}
		if len(s.ssoRoleFlow.rows) > 0 {
			status += fmt.Sprintf(", %d rows", len(s.ssoRoleFlow.rows))
		}
		return status
	case contextTableModeResourceRegionPicker:
		if !s.regionFlow.load.Active() {
			return ""
		}
		status := s.regionFlow.load.Summary("regions")
		if len(s.regionFlow.regions) > 0 {
			status += fmt.Sprintf(", %d regions", len(s.regionFlow.regions))
		}
		return status
	default:
		return ""
	}
}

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

// footerView renders the transient status line plus the help. The status is
// collapsed to a single, width-clamped line: AWS SDK error strings (set into
// m.status by the errMsg handler) can be long and can embed newlines, and the
// status style carries no width bound, so without this a multi-line error would
// inflate the footer past its reserved height and push the body out of the
// AltScreen frame. bodyHeight() measures this view's real height, so keeping it
// to one status line keeps the layout honest.
//
// The help is context-sensitive: it renders the active screen/overlay's live
// bindings (see helpKeyMap) rather than the global keyMap superset, so e.g. the
// SSO-config and device-auth screens no longer advertise a/g/s/c hotkeys that
// handleGlobalKeys gates to no-ops there. This stays a side-effect-free read —
// propagateSize renders this view to MEASURE the footer height, so it must not
// mutate model state.
func (m model) footerView() string {
	status := ""
	if m.status != "" {
		style := dimStyle
		if strings.HasPrefix(m.status, "⚠") {
			style = errStyle
		}
		if m.width > 0 {
			style = style.MaxWidth(m.width)
		}
		status = style.Render(strings.ReplaceAll(m.status, "\n", " "))
	}
	helpView := m.help.View(m.helpKeyMap())
	if m.width > 0 {
		helpView = clampLines(helpView, m.width)
	}
	return clearLinesToEnd(lipgloss.JoinVertical(lipgloss.Left, status, helpView))
}

// helpKeyMap returns the help.KeyMap the footer renders. Screens with an explicit
// help layout can keep stable navigation/global table help in the footer while
// the header carries context-specific actions. Screens without a layout fall
// back to their legacy helpBindings split by activeHelpLayout.
func (m model) helpKeyMap() help.KeyMap {
	layout := m.activeHelpLayout()
	if layout.Footer == nil {
		return m.keys
	}
	return bindingHelp(append(append([]key.Binding{}, layout.Footer...), m.keys.Help))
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
func ansiTruncate(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

func clearLinesToEnd(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = line + "\x1b[K"
	}
	return strings.Join(lines, "\n")
}

func clampLines(s string, width int) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "…")
	}
	return strings.Join(lines, "\n")
}

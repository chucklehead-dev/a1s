package main

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

func (m model) View() tea.View {
	if m.width == 0 {
		v := tea.NewView("starting…")
		v.AltScreen = true
		return v
	}

	content := clearLinesToEnd(m.shellView())

	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func (m model) shellView() string {
	return tuishell.Render(tuishell.FrameSpec{
		Width:       m.width,
		Height:      m.height,
		Header:      m.shellHeader(),
		Prompt:      m.shellPrompt(),
		BodyTitle:   m.shellBodyTitle(),
		Body:        m.shellBody(),
		Breadcrumbs: m.shellBreadcrumbs(),
		Activity:    m.shellActivity(),
		Toast:       m.shellToast(),
		Footer:      m.shellFooter(),
		Styles:      m.shellStyles(),
	})
}

func (m model) shellStyles() tuishell.RenderStyles {
	promptBorder := paletteBorderColor
	if m.overlay == overlayResourceFilter {
		promptBorder = filterFrameColor
	}
	return tuishell.RenderStyles{
		HeaderLabel:       headerLabelStyle,
		HeaderValue:       headerValueStyle,
		HeaderLogo:        headerLogoStyle,
		BodyBorderColor:   tableBorderColor,
		PromptBorderColor: promptBorder,
	}
}

func (m model) shellPrompt() string {
	if !m.commandPromptVisible() {
		return ""
	}
	if m.overlay == overlayResourceFilter {
		return m.resourceFilter.promptLine()
	}
	return m.resourceType.promptLine()
}

func (m model) commandPromptVisible() bool {
	return m.overlay == overlayTypePalette || m.overlay == overlayResourceFilter || (m.overlay == overlayNone && m.state == screenResourceType)
}

func (m model) shellBody() string {
	if m.overlay == overlayTypePalette || m.overlay == overlayResourceFilter {
		return m.underlyingBody()
	}
	if m.overlay == overlaySaveExport {
		return m.bodyWithModal(m.underlyingBody(), modalBox(m.saveExport.view(&m), m.bodyWidth(), m.bodyHeight()))
	}
	if m.overlay == overlayError {
		return m.bodyWithModal(m.underlyingBody(), modalBox(m.errorModal.view(&m), m.bodyWidth(), m.bodyHeight()))
	}
	if m.overlay == overlayNone && m.state == screenResourceType {
		return ""
	}
	return m.activeBody()
}

func (m model) bodyWithModal(body, modal string) string {
	w, h := m.bodyWidth(), m.bodyHeight()
	if w < 1 || h < 1 {
		return body
	}
	base := fixedBodyBlock(body, w, h)
	modalW := lipgloss.Width(modal)
	modalH := lipgloss.Height(modal)
	x := (w - modalW) / 2
	if x < 0 {
		x = 0
	}
	y := (h - modalH) / 2
	if y < 0 {
		y = 0
	}
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(base).X(0).Y(0).Z(0),
		lipgloss.NewLayer(modal).X(x).Y(y).Z(1),
	).Render()
}

func fixedBodyBlock(body string, width, height int) string {
	lines := tuishell.SplitLines(body)
	out := make([]string, height)
	for i := range out {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out[i] = tuishell.Fit(line, width)
	}
	return strings.Join(out, "\n")
}

func (m model) underlyingBody() string {
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(&m).view(&m)
	}
	return ""
}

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
		if !s.a1sLoad.Active() {
			return ""
		}
		status := s.a1sLoad.Summary("SSO roles")
		accountsKnown := s.a1sAccountsKnown
		accountsDone := s.a1sAccountsDone
		if accountsDone > accountsKnown {
			accountsDone = accountsKnown
		}
		if accountsKnown > 0 {
			status += fmt.Sprintf(", accounts %d/%d", accountsDone, accountsKnown)
		}
		if len(s.a1sRows) > 0 {
			status += fmt.Sprintf(", %d rows", len(s.a1sRows))
		}
		return status
	case contextTableModeResourceRegionPicker:
		if !s.resLoad.Active() {
			return ""
		}
		status := s.resLoad.Summary("regions")
		if len(s.resRegions) > 0 {
			status += fmt.Sprintf(", %d regions", len(s.resRegions))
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

// activeBody renders the active overlay (if any) or the active screen. It takes
// the address of the value receiver deliberately: View renders from a COPY of
// the model, so the registry accessor must return &m.<field> on this copy to
// address the rendered state, not a captured pointer to some other instance.
func (m model) activeBody() string {
	if m.overlay != overlayNone {
		if e, ok := overlayRegistry[m.overlay]; ok {
			return e.get(&m).view(&m)
		}
	}
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(&m).view(&m)
	}
	return ""
}

// overlayLabel is the header badge text for an open overlay. overlayNone and
// any unregistered kind yield "" via the zero-value entry.
func overlayLabel(o overlayKind) string {
	return overlayRegistry[o].label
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

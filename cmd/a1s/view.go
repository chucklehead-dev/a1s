package main

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/config"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

// compactListStyles returns the default list styles with the bottom padding
// removed from the title bar and status bar, so picker lists don't carry a
// blank line after the title and after the "N items" status row. The breadcrumb
// header already provides context, so this chrome can be tight.
func compactListStyles() list.Styles {
	s := list.DefaultStyles(true)
	s.TitleBar = s.TitleBar.PaddingBottom(0)
	s.StatusBar = s.StatusBar.PaddingBottom(0)
	return s
}

// palette is the set of ANSI16 theme colors every style is derived from.
// The package-level `active` palette is the single source; rebuildStyles(active)
// bakes it into the styles below via lipgloss.Color. ANSI strings (not
// lipgloss.Color values) keep the palette a plain, comparable config value.
type palette struct {
	accent        string
	dim           string
	err           string
	crumb         string
	crumbBg       string
	headerLabel   string
	headerValue   string
	hotkeyLabel   string
	hotkeyDesc    string
	titlePunct    string
	titleScope    string
	titleCount    string
	filterFrame   string
	logo          string
	tableBorder   string
	paletteBorder string
	diffAdd       string // added lines in the update diff ('+')
	diffDel       string // removed lines in the update diff ('-')
}

type Styles struct {
	Accent        lipgloss.Style
	Dim           lipgloss.Style
	Err           lipgloss.Style
	Header        lipgloss.Style
	Crumb         lipgloss.Style
	HeaderLabel   lipgloss.Style
	HeaderValue   lipgloss.Style
	HotkeyLabel   lipgloss.Style
	HotkeyDesc    lipgloss.Style
	TitlePunct    lipgloss.Style
	TitleScope    lipgloss.Style
	TitleCount    lipgloss.Style
	FilterBadge   lipgloss.Style
	HeaderLogo    lipgloss.Style
	Sep           lipgloss.Style
	DiffAdd       lipgloss.Style
	DiffDel       lipgloss.Style
	TableBorder   string
	PaletteBorder string
	FilterFrame   string
}

// defaultPalette is the built-in theme. applyTheme overlays non-empty config
// fields onto a copy of it, so an absent/partial theme renders byte-identically
// to these defaults. diffAdd/diffDel are not (yet) exposed in the user Theme —
// they default to the conventional git green/red and are themeable later by adding
// them to config.Theme + applyTheme.
var defaultPalette = palette{
	accent:        "13",
	dim:           "8",
	err:           "9",
	crumb:         "8",
	crumbBg:       "11",
	headerLabel:   "12",
	headerValue:   "15",
	hotkeyLabel:   "12",
	hotkeyDesc:    "15",
	titlePunct:    "14",
	titleScope:    "13",
	titleCount:    "15",
	filterFrame:   "15",
	logo:          "11",
	tableBorder:   "4",
	paletteBorder: "14",
	diffAdd:       "10",
	diffDel:       "9",
}

// active is the palette currently in effect. applyTheme reassigns it once at
// startup (before tea.NewProgram); every render reads the styles derived from it.
var active = defaultPalette

// The package styles, derived from `active` by rebuildStyles (called from init
// and applyTheme). They are package vars so every screen reads them directly;
// rebuildStyles reassigns them whenever the palette changes, since lipgloss bakes
// the color in by value at construction.
var (
	accentStyle        lipgloss.Style
	dimStyle           lipgloss.Style
	errStyle           lipgloss.Style
	headerStyle        lipgloss.Style
	crumbStyle         lipgloss.Style
	headerLabelStyle   lipgloss.Style
	headerValueStyle   lipgloss.Style
	hotkeyLabelStyle   lipgloss.Style
	hotkeyDescStyle    lipgloss.Style
	titlePunctStyle    lipgloss.Style
	titleScopeStyle    lipgloss.Style
	titleCountStyle    lipgloss.Style
	filterBadgeStyle   lipgloss.Style
	headerLogoStyle    lipgloss.Style
	sepStyle           lipgloss.Style
	diffAddStyle       lipgloss.Style
	diffDelStyle       lipgloss.Style
	tableBorderColor   string
	paletteBorderColor string
	filterFrameColor   string
)

func init() { rebuildStyles(active) }

// rebuildStyles re-derives every package style from p. It is the SINGLE place the
// color→style dependencies live (accent feeds accentStyle + headerStyle's
// background; dim feeds dimStyle + sepStyle), so adding a themed style means
// adding it here — and applyTheme/init stay free of any per-color knowledge.
func rebuildStyles(p palette) {
	installStyles(stylesFromPalette(p))
}

func stylesFromPalette(p palette) Styles {
	return Styles{
		Accent: lipgloss.NewStyle().Foreground(lipgloss.Color(p.accent)).Bold(true),
		Dim:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.dim)),
		Err:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.err)),
		Header: lipgloss.NewStyle().
			Background(lipgloss.Color(p.accent)).
			Foreground(lipgloss.Color(p.headerValue)).
			Bold(true).
			Padding(0, 1),
		Crumb:         lipgloss.NewStyle().Foreground(lipgloss.Color(p.crumb)).Background(lipgloss.Color(p.crumbBg)).Padding(0, 1),
		HeaderLabel:   lipgloss.NewStyle().Foreground(lipgloss.Color(p.headerLabel)),
		HeaderValue:   lipgloss.NewStyle().Foreground(lipgloss.Color(p.headerValue)).Bold(true),
		HotkeyLabel:   lipgloss.NewStyle().Foreground(lipgloss.Color(p.hotkeyLabel)).Bold(true),
		HotkeyDesc:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.hotkeyDesc)).Faint(true),
		TitlePunct:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.titlePunct)),
		TitleScope:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.titleScope)),
		TitleCount:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.titleCount)),
		FilterBadge:   lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color(p.filterFrame)),
		HeaderLogo:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.logo)).Bold(true),
		Sep:           lipgloss.NewStyle().Foreground(lipgloss.Color(p.dim)),
		DiffAdd:       lipgloss.NewStyle().Foreground(lipgloss.Color(p.diffAdd)),
		DiffDel:       lipgloss.NewStyle().Foreground(lipgloss.Color(p.diffDel)),
		TableBorder:   p.tableBorder,
		PaletteBorder: p.paletteBorder,
		FilterFrame:   p.filterFrame,
	}
}

func packageStyles() Styles {
	return Styles{
		Accent:        accentStyle,
		Dim:           dimStyle,
		Err:           errStyle,
		Header:        headerStyle,
		Crumb:         crumbStyle,
		HeaderLabel:   headerLabelStyle,
		HeaderValue:   headerValueStyle,
		HotkeyLabel:   hotkeyLabelStyle,
		HotkeyDesc:    hotkeyDescStyle,
		TitlePunct:    titlePunctStyle,
		TitleScope:    titleScopeStyle,
		TitleCount:    titleCountStyle,
		FilterBadge:   filterBadgeStyle,
		HeaderLogo:    headerLogoStyle,
		Sep:           sepStyle,
		DiffAdd:       diffAddStyle,
		DiffDel:       diffDelStyle,
		TableBorder:   tableBorderColor,
		PaletteBorder: paletteBorderColor,
		FilterFrame:   filterFrameColor,
	}
}

func installStyles(s Styles) {
	accentStyle = s.Accent
	dimStyle = s.Dim
	errStyle = s.Err
	headerStyle = s.Header
	crumbStyle = s.Crumb
	headerLabelStyle = s.HeaderLabel
	headerValueStyle = s.HeaderValue
	hotkeyLabelStyle = s.HotkeyLabel
	hotkeyDescStyle = s.HotkeyDesc
	titlePunctStyle = s.TitlePunct
	titleScopeStyle = s.TitleScope
	titleCountStyle = s.TitleCount
	filterBadgeStyle = s.FilterBadge
	headerLogoStyle = s.HeaderLogo
	sepStyle = s.Sep
	diffAddStyle = s.DiffAdd
	diffDelStyle = s.DiffDel
	tableBorderColor = s.TableBorder
	paletteBorderColor = s.PaletteBorder
	filterFrameColor = s.FilterFrame
}

// applyTheme overlays non-empty config color overrides onto the default palette
// and rebuilds the styles, once at startup before tea.NewProgram. This is the
// deliberately low-risk approach: rather than thread a styles struct through
// every screen, the package palette is mutated once so every later render reads
// the override. An empty/absent field keeps the default, so a config with no
// theme: section (or a partial one) renders byte-identically to the built-in
// defaults — which the stripped golden suite and screen_ssoconfig_test (asserting
// default accentStyle/dimStyle output) depend on. Validation is intentionally
// minimal: a value that isn't a Lip Gloss ANSI16 color ("0" through "15") is
// ignored, so a typo can't blank the UI.
func applyTheme(t config.Theme) {
	p := defaultPalette
	if c := validANSI16Color(t.Accent); c != "" {
		p.accent = c
	}
	if c := validANSI16Color(t.Dim); c != "" {
		p.dim = c
	}
	if c := validANSI16Color(t.Err); c != "" {
		p.err = c
	}
	if c := validANSI16Color(t.Crumb); c != "" {
		p.crumb = c
	}
	active = p
	rebuildStyles(active)
}

// validANSI16Color returns s if it is one of Lip Gloss' ANSI16 color indexes
// ("0" through "15"), else "". Keeping the app palette inside the 4-bit range
// avoids terminal-profile-dependent hex/truecolor degradation.
func validANSI16Color(s string) string {
	if s == "" {
		return ""
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 15 {
		return ""
	}
	if strconv.Itoa(n) != s {
		return ""
	}
	return s
}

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
		if !s.a1sLoading && s.a1sPending == 0 {
			return ""
		}
		total := s.a1sTotal
		if total <= 0 {
			total = s.a1sPending
		}
		done := total - s.a1sPending
		if done < 0 {
			done = 0
		}
		status := fmt.Sprintf("SSO roles: %d complete, %d pending", done, max(0, s.a1sPending))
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
		if !s.resLoading && s.resPending == 0 {
			return ""
		}
		total := s.resTotal
		if total <= 0 {
			total = s.resPending
		}
		done := total - s.resPending
		if done < 0 {
			done = 0
		}
		status := fmt.Sprintf("regions: %d complete, %d pending", done, max(0, s.resPending))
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

package main

import (
	"strconv"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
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
// to these defaults. diffAdd/diffDel are not (yet) exposed in the user Theme -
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

// rebuildStyles re-derives every package style from p. It is the single place the
// color-to-style dependencies live, so adding a themed style means adding it here
// while applyTheme/init stay free of any per-color knowledge.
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
// and rebuilds the styles, once at startup before tea.NewProgram. An empty or
// partial theme renders byte-identically to the built-in defaults.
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

// Package theme owns the color palette and style-set types: the ANSI16
// Palette every style derives from, the Styles bundle screens render with,
// and the shared table/list style constructors. This package is pure values
// and constructors; cmd/a1s derives one Styles value per model from the
// config theme (stylesForTheme) and wires it into the model and the cluster
// Sessions — there are no style globals anywhere.
package theme

import (
	"strconv"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
)

// TableStyles is the shared bubbles/table style set (reverse-video selection).
func TableStyles() table.Styles {
	styles := table.DefaultStyles()
	styles.Selected = lipgloss.NewStyle().Reverse(true)
	return styles
}

// CompactListStyles returns the default list styles with the bottom padding
// removed from the title bar and status bar, so picker lists don't carry a
// blank line after the title and after the "N items" status row. The breadcrumb
// header already provides context, so this chrome can be tight.
func CompactListStyles() list.Styles {
	s := list.DefaultStyles(true)
	s.TitleBar = s.TitleBar.PaddingBottom(0)
	s.StatusBar = s.StatusBar.PaddingBottom(0)
	return s
}

// Palette is the set of ANSI16 theme colors every style is derived from;
// FromPalette bakes it into the styles below via lipgloss.Color. ANSI strings
// (not lipgloss.Color values) keep the Palette a plain, comparable config
// value.
type Palette struct {
	Accent        string
	Dim           string
	Err           string
	Crumb         string
	CrumbBg       string
	HeaderLabel   string
	HeaderValue   string
	HotkeyLabel   string
	HotkeyDesc    string
	TitlePunct    string
	TitleScope    string
	TitleCount    string
	FilterFrame   string
	Logo          string
	TableBorder   string
	PaletteBorder string
	DiffAdd       string // added lines in the update diff ('+')
	DiffDel       string // removed lines in the update diff ('-')
}

type Styles struct {
	Accent        lipgloss.Style
	Dim           lipgloss.Style
	Err           lipgloss.Style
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
	DiffAdd       lipgloss.Style
	DiffDel       lipgloss.Style
	TableBorder   string
	ProgressFill  string
	PaletteBorder string
	FilterFrame   string
}

// Default is the built-in theme. cmd/a1s' paletteForTheme overlays non-empty
// config fields onto a copy of it, so an absent/partial theme renders
// byte-identically to these defaults. DiffAdd/DiffDel are not (yet) exposed in
// the user Theme - they default to the conventional git green/red and are
// themeable later by adding them to config.Theme + paletteForTheme.
var Default = Palette{
	Accent:        "13",
	Dim:           "8",
	Err:           "9",
	Crumb:         "8",
	CrumbBg:       "11",
	HeaderLabel:   "12",
	HeaderValue:   "15",
	HotkeyLabel:   "12",
	HotkeyDesc:    "15",
	TitlePunct:    "14",
	TitleScope:    "13",
	TitleCount:    "15",
	FilterFrame:   "15",
	Logo:          "11",
	TableBorder:   "4",
	PaletteBorder: "14",
	DiffAdd:       "10",
	DiffDel:       "9",
}

func FromPalette(p Palette) Styles {
	return Styles{
		Accent:        lipgloss.NewStyle().Foreground(lipgloss.Color(p.Accent)).Bold(true),
		Dim:           lipgloss.NewStyle().Foreground(lipgloss.Color(p.Dim)),
		Err:           lipgloss.NewStyle().Foreground(lipgloss.Color(p.Err)),
		Crumb:         lipgloss.NewStyle().Foreground(lipgloss.Color(p.Crumb)).Background(lipgloss.Color(p.CrumbBg)).Padding(0, 1),
		HeaderLabel:   lipgloss.NewStyle().Foreground(lipgloss.Color(p.HeaderLabel)),
		HeaderValue:   lipgloss.NewStyle().Foreground(lipgloss.Color(p.HeaderValue)).Bold(true),
		HotkeyLabel:   lipgloss.NewStyle().Foreground(lipgloss.Color(p.HotkeyLabel)).Bold(true),
		HotkeyDesc:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.HotkeyDesc)).Faint(true),
		TitlePunct:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.TitlePunct)),
		TitleScope:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.TitleScope)),
		TitleCount:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.TitleCount)),
		FilterBadge:   lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color(p.FilterFrame)),
		HeaderLogo:    lipgloss.NewStyle().Foreground(lipgloss.Color(p.Logo)).Bold(true),
		DiffAdd:       lipgloss.NewStyle().Foreground(lipgloss.Color(p.DiffAdd)),
		DiffDel:       lipgloss.NewStyle().Foreground(lipgloss.Color(p.DiffDel)),
		TableBorder:   p.TableBorder,
		ProgressFill:  p.TitleScope,
		PaletteBorder: p.PaletteBorder,
		FilterFrame:   p.FilterFrame,
	}
}

// ValidANSI16Color returns s if it is one of Lip Gloss' ANSI16 color indexes
// ("0" through "15"), else "". Keeping the app Palette inside the 4-bit range
// avoids terminal-profile-dependent hex/truecolor degradation.
func ValidANSI16Color(s string) string {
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

// Truncate clamps s to width display cells (ANSI-aware), returning s
// unchanged when it already fits.
func Truncate(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

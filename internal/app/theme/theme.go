// Package theme owns the color palette and style-set types: the Palette
// every style derives from, the Styles bundle screens render with, the Skin
// color-document schema (with the embedded built-in skins), and the shared
// table/list style constructors. This package is pure values and
// constructors; cmd/a1s derives one Styles value per model from the config
// (defaults ← skin ← inline theme) and wires it into the model and the
// cluster Sessions — there are no style globals anywhere.
package theme

import (
	"strconv"
	"strings"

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

// Palette is the set of theme colors every style is derived from; FromPalette
// bakes it into the styles below via lipgloss.Color. Color strings (not
// lipgloss.Color values) keep the Palette a plain, comparable config value.
// Accepted color forms are documented on ValidColor.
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
	ProgressFill  string // the export progress bar's filled cells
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

// Default is the built-in theme. cmd/a1s overlays the selected skin and then
// the non-empty inline config theme fields onto a copy of it, so an
// absent/partial theme renders byte-identically to these defaults. The
// embedded "default" skin mirrors these exact values; keep them in sync.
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
	ProgressFill:  "13",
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
		ProgressFill:  p.ProgressFill,
		PaletteBorder: p.PaletteBorder,
		FilterFrame:   p.FilterFrame,
	}
}

// DefaultColor is the color keyword selecting the terminal's own default:
// lipgloss parses it as NoColor, so foregrounds render with the terminal text
// color and backgrounds are not drawn.
const DefaultColor = "default"

// ValidColor returns s if it is an accepted theme color token, else "".
// Accepted forms:
//   - an ANSI color index in canonical integer form: "0"–"15" (ANSI16) or
//     "16"–"255" (the 256-color extension);
//   - a hex color, "#rgb" or "#rrggbb";
//   - the keyword "default" (see DefaultColor).
//
// lipgloss.Color handles per-profile degradation of hex/256-color values, so
// accepting them cannot break ANSI-only terminals. Anything else is rejected
// to "" so an invalid config value falls back field-wise to the layer below
// (widen, not break).
func ValidColor(s string) string {
	if s == DefaultColor {
		return s
	}
	if strings.HasPrefix(s, "#") {
		return validHexColor(s)
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 255 || strconv.Itoa(n) != s {
		return ""
	}
	return s
}

func validHexColor(s string) string {
	digits := s[1:]
	if len(digits) != 3 && len(digits) != 6 {
		return ""
	}
	for _, r := range digits {
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex {
			return ""
		}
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

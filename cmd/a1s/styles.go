package main

import (
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// The palette and style-set TYPES live in internal/app/theme; this file keeps
// the mutable plumbing: the active palette, the package style globals every
// screen reads, and the startup theme application.
type Styles = theme.Styles

// active is the palette currently in effect. applyTheme reassigns it once at
// startup (before tea.NewProgram); every render reads the styles derived from it.
var active = theme.Default

// The package styles, derived from `active` by rebuildStyles (called from init
// and applyTheme). They are package vars so every screen reads them directly;
// rebuildStyles reassigns them whenever the palette changes, since lipgloss bakes
// the color in by value at construction.
var (
	accentStyle        lipgloss.Style
	dimStyle           lipgloss.Style
	errStyle           lipgloss.Style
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
	diffAddStyle       lipgloss.Style
	diffDelStyle       lipgloss.Style
	tableBorderColor   string
	progressFillColor  string
	paletteBorderColor string
	filterFrameColor   string
)

func init() { rebuildStyles(active) }

// rebuildStyles re-derives every package style from p via theme.FromPalette,
// the single place the color-to-style dependencies live.
func rebuildStyles(p theme.Palette) {
	installStyles(theme.FromPalette(p))
}

func packageStyles() Styles {
	return Styles{
		Accent:        accentStyle,
		Dim:           dimStyle,
		Err:           errStyle,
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
		DiffAdd:       diffAddStyle,
		DiffDel:       diffDelStyle,
		TableBorder:   tableBorderColor,
		ProgressFill:  progressFillColor,
		PaletteBorder: paletteBorderColor,
		FilterFrame:   filterFrameColor,
	}
}

func installStyles(s Styles) {
	accentStyle = s.Accent
	dimStyle = s.Dim
	errStyle = s.Err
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
	diffAddStyle = s.DiffAdd
	diffDelStyle = s.DiffDel
	tableBorderColor = s.TableBorder
	progressFillColor = s.ProgressFill
	paletteBorderColor = s.PaletteBorder
	filterFrameColor = s.FilterFrame
}

// applyTheme overlays non-empty config color overrides onto the default palette
// and rebuilds the styles, once at startup before tea.NewProgram. An empty or
// partial theme renders byte-identically to the built-in defaults.
func applyTheme(t config.Theme) {
	p := theme.Default
	if c := theme.ValidANSI16Color(t.Accent); c != "" {
		p.Accent = c
	}
	if c := theme.ValidANSI16Color(t.Dim); c != "" {
		p.Dim = c
	}
	if c := theme.ValidANSI16Color(t.Err); c != "" {
		p.Err = c
	}
	if c := theme.ValidANSI16Color(t.Crumb); c != "" {
		p.Crumb = c
	}
	active = p
	rebuildStyles(active)
}

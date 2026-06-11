package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// The palette and style-set TYPES live in internal/app/theme. The app reads
// styles from exactly one place: the theme.Styles value derived here from the
// config theme and wired into the model (m.styles) and the cluster Sessions
// at construction. There are no package style globals.
type Styles = theme.Styles

// stylesForTheme derives the app's Styles value object from a config theme:
// non-empty valid ANSI16 overrides overlay the default palette. Pure — an
// empty or partial theme renders byte-identically to the built-in defaults,
// and because nothing is mutated, call order cannot matter.
func stylesForTheme(t config.Theme) Styles {
	return theme.FromPalette(paletteForTheme(t))
}

// paletteForTheme overlays non-empty config color overrides onto a copy of
// the default palette. Values outside the ANSI16 range are ignored, keeping
// the palette inside the 4-bit range.
func paletteForTheme(t config.Theme) theme.Palette {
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
	return p
}

package main

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// TestPaletteForThemeOverlaysDefaults checks the palette overlay logic:
// non-empty + valid fields override, unset fields keep the default, and a
// non-ANSI16 typo is ignored. paletteForTheme is pure, so no global state is
// snapshotted or restored.
func TestPaletteForThemeOverlaysDefaults(t *testing.T) {
	p := paletteForTheme(config.Theme{Accent: "5", Crumb: "11"})
	if p.Accent != "5" {
		t.Errorf("accent = %q, want overridden 5", p.Accent)
	}
	if p.Crumb != "11" {
		t.Errorf("crumb = %q, want overridden 11", p.Crumb)
	}
	// Unset fields keep the built-in defaults.
	if p.Dim != theme.Default.Dim || p.Err != theme.Default.Err {
		t.Errorf("unset fields drifted: dim=%q err=%q", p.Dim, p.Err)
	}

	// Invalid values are rejected by ValidColor, so the default survives;
	// hex and ANSI256 are part of the accepted vocabulary.
	if p := paletteForTheme(config.Theme{Accent: "purple"}); p.Accent != theme.Default.Accent {
		t.Errorf("invalid accent should fall back to default, got %q", p.Accent)
	}
	if p := paletteForTheme(config.Theme{Accent: "#010203"}); p.Accent != "#010203" {
		t.Errorf("hex accent should be accepted, got %q", p.Accent)
	}
	if p := paletteForTheme(config.Theme{Dim: "240"}); p.Dim != "240" {
		t.Errorf("ANSI256 dim should be accepted, got %q", p.Dim)
	}

	// An empty theme is identity onto the defaults.
	if p := paletteForTheme(config.Theme{}); p != theme.Default {
		t.Errorf("empty theme should equal theme.Default, got %+v", p)
	}
}

// TestNewModelDerivesThemedStylesWithoutGlobals proves theme application
// ordering cannot matter: constructing a model from a config carrying a
// custom Theme lands the themed styles in m.styles with no global mutation
// (there is nothing to call before newModel).
func TestNewModelDerivesThemedStylesWithoutGlobals(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m := newModel(st, config.Config{Theme: config.Theme{Accent: "5", Crumb: "11"}}, config.Creds{})

	want := theme.FromPalette(paletteForTheme(config.Theme{Accent: "5", Crumb: "11"}))
	if got := m.styles.Accent.Render("x"); got != want.Accent.Render("x") {
		t.Errorf("themed accent style did not land in m.styles: got %q want %q", got, want.Accent.Render("x"))
	}
	if got := m.styles.Crumb.Render("x"); got != want.Crumb.Render("x") {
		t.Errorf("themed crumb style did not land in m.styles: got %q want %q", got, want.Crumb.Render("x"))
	}
	// And the themed value differs from the default, so the assertion above
	// cannot pass vacuously.
	def := theme.FromPalette(theme.Default)
	if m.styles.Accent.Render("x") == def.Accent.Render("x") {
		t.Error("themed accent renders identically to the default; theme was not applied")
	}
}

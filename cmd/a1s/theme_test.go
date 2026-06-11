package main

import (
	"os"
	"path/filepath"
	"reflect"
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

// writeSkinFile drops a skin document into <dir>/themes/<name>.yaml.
func writeSkinFile(t *testing.T, dir, name, body string) {
	t.Helper()
	themes := filepath.Join(dir, "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatalf("mkdir themes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(themes, name+".yaml"), []byte(body), 0o644); err != nil {
		t.Fatalf("write skin: %v", err)
	}
}

// TestPaletteForConfigResolutionOrder proves the shipped layering: built-in
// defaults ← skin file ← inline theme block. The skin sets accent+dim, the
// inline theme re-overrides accent; err inherits the default.
func TestPaletteForConfigResolutionOrder(t *testing.T) {
	dir := t.TempDir()
	writeSkinFile(t, dir, "test-skin", "accent: \"#111111\"\ndim: \"240\"\n")

	p := paletteForConfig(filepath.Join(dir, "themes"), config.Config{
		Skin:  "test-skin",
		Theme: config.Theme{Accent: "5"},
	})

	if p.Accent != "5" {
		t.Errorf("accent = %q, want the inline theme to win over the skin", p.Accent)
	}
	if p.Dim != "240" {
		t.Errorf("dim = %q, want the skin to win over the default", p.Dim)
	}
	if p.Err != theme.Default.Err {
		t.Errorf("err = %q, want the built-in default", p.Err)
	}
}

// TestPaletteForConfigSkinDefaultIsByteIdentical: `skin: default`, an absent
// skin, and an unknown/unreadable skin all resolve to exactly theme.Default,
// so the styled frames (and the golden suite shot through them) are
// byte-identical to a build without the skin feature.
func TestPaletteForConfigSkinDefaultIsByteIdentical(t *testing.T) {
	themesDir := filepath.Join(t.TempDir(), "themes") // does not exist
	for name, cfg := range map[string]config.Config{
		"absent skin":      {},
		"skin default":     {Skin: "default"},
		"unknown skin":     {Skin: "no-such-skin"},
		"invalid name":     {Skin: "../escape"},
		"nil themes store": {Skin: "default"},
	} {
		if p := paletteForConfig(themesDir, cfg); p != theme.Default {
			t.Errorf("%s: palette = %+v, want theme.Default", name, p)
		}
	}

	// Render-level identity for the styles derived from the two configs.
	def := theme.FromPalette(theme.Default)
	skinned := theme.FromPalette(paletteForConfig(themesDir, config.Config{Skin: "default"}))
	if def.Accent.Render("x") != skinned.Accent.Render("x") || def.Crumb.Render("x") != skinned.Crumb.Render("x") {
		t.Error("skin: default must render byte-identically to the built-in defaults")
	}
}

// TestPaletteForConfigBuiltinSkin: selecting a built-in by name lands its
// full palette (spot-checked through a model so the wiring into m.styles is
// covered too).
func TestPaletteForConfigBuiltinSkin(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m := newModel(st, config.Config{Skin: "catppuccin-mocha"}, config.Creds{})

	mocha, ok := theme.BuiltinSkin("catppuccin-mocha")
	if !ok {
		t.Fatal("catppuccin-mocha builtin missing")
	}
	want := theme.FromPalette(mocha.Overlay(theme.Default))
	if got := m.styles.Accent.Render("x"); got != want.Accent.Render("x") {
		t.Errorf("mocha accent did not land in m.styles: got %q want %q", got, want.Accent.Render("x"))
	}
	if m.basePalette.Accent != "#cba6f7" {
		t.Errorf("basePalette accent = %q, want the mocha mauve hex", m.basePalette.Accent)
	}
	// Distinct from the default, so the assertions cannot pass vacuously.
	if m.styles.Accent.Render("x") == theme.FromPalette(theme.Default).Accent.Render("x") {
		t.Error("mocha accent renders identically to the default; the skin was not applied")
	}
}

// TestResolveSkinUserFileShadowsBuiltin: a themes/ file named like a built-in
// wins (customisation by shadowing), and a malformed user file resolves to NO
// skin layer rather than falling through to the shadowed built-in.
func TestResolveSkinUserFileShadowsBuiltin(t *testing.T) {
	dir := t.TempDir()
	writeSkinFile(t, dir, "catppuccin-mocha", "accent: \"42\"\n")
	themesDir := filepath.Join(dir, "themes")

	skin, ok := resolveSkin(themesDir, "catppuccin-mocha")
	if !ok || skin.Accent != "42" {
		t.Errorf("resolveSkin = %+v ok=%v, want the shadowing user file", skin, ok)
	}

	writeSkinFile(t, dir, "catppuccin-mocha", ":\tnot yaml")
	if _, ok := resolveSkin(themesDir, "catppuccin-mocha"); ok {
		t.Error("a malformed user file must resolve to no skin layer, not the shadowed built-in")
	}
}

// TestAvailableSkinNames merges the built-ins with the themes/ directory,
// deduped and sorted; non-yaml entries and hidden/invalid names are skipped.
func TestAvailableSkinNames(t *testing.T) {
	dir := t.TempDir()
	writeSkinFile(t, dir, "corp", "accent: \"5\"\n")
	writeSkinFile(t, dir, "default", "accent: \"5\"\n") // dedup against the builtin
	themes := filepath.Join(dir, "themes")
	if err := os.WriteFile(filepath.Join(themes, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := availableSkinNames(themes)
	want := []string{"catppuccin-latte", "catppuccin-mocha", "corp", "default"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("availableSkinNames = %v, want %v", got, want)
	}

	if got := availableSkinNames(""); !reflect.DeepEqual(got, theme.BuiltinSkinNames()) {
		t.Errorf("no themes dir should yield exactly the built-ins, got %v", got)
	}
}

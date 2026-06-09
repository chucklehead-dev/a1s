package main

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// TestApplyThemeOverlaysDefaults checks the palette overlay logic: non-empty +
// valid fields override, unset fields keep the default, and a non-ANSI16 typo is
// ignored. applyTheme mutates package globals (active + the styles), so the test
// snapshots and restores them — and does NOT call t.Parallel, so it can't race a
// golden test. (Per the theming notes, applyTheme is never used to assert on
// rendered output for exactly this reason; this only asserts the resolved palette.)
func TestApplyThemeOverlaysDefaults(t *testing.T) {
	savedActive := active
	savedStyles := packageStyles()
	t.Cleanup(func() {
		active = savedActive
		installStyles(savedStyles)
	})

	applyTheme(config.Theme{Accent: "5", Crumb: "11"})
	if active.accent != "5" {
		t.Errorf("accent = %q, want overridden 5", active.accent)
	}
	if active.crumb != "11" {
		t.Errorf("crumb = %q, want overridden 11", active.crumb)
	}
	// Unset fields keep the built-in defaults.
	if active.dim != defaultPalette.dim || active.err != defaultPalette.err {
		t.Errorf("unset fields drifted: dim=%q err=%q", active.dim, active.err)
	}

	// Non-ANSI16 values are rejected by validANSI16Color, so the default survives.
	applyTheme(config.Theme{Accent: "purple"})
	if active.accent != defaultPalette.accent {
		t.Errorf("non-ANSI16 accent should fall back to default, got %q", active.accent)
	}
	applyTheme(config.Theme{Accent: "#010203"})
	if active.accent != defaultPalette.accent {
		t.Errorf("hex accent should fall back to default, got %q", active.accent)
	}

	// An empty theme is identity onto the defaults.
	applyTheme(config.Theme{})
	if active != defaultPalette {
		t.Errorf("empty theme should equal defaultPalette, got %+v", active)
	}
}

func TestDefaultStyleValueRendersByteIdentical(t *testing.T) {
	savedActive := active
	savedStyles := packageStyles()
	t.Cleanup(func() {
		active = savedActive
		installStyles(savedStyles)
	})

	active = defaultPalette
	rebuildStyles(defaultPalette)
	m := newTestModel(t)
	before := m.View().Content

	installStyles(m.styles)
	after := m.View().Content
	if after != before {
		t.Fatal("model Styles value should render byte-identically to default global style shims")
	}
}

// TestValidANSI16Color exercises validANSI16Color directly (never via
// applyTheme, which mutates package state): Lip Gloss ANSI16 indexes pass
// through, and anything else is rejected to "".
func TestValidANSI16Color(t *testing.T) {
	for _, s := range []string{"0", "1", "8", "15"} {
		if got := validANSI16Color(s); got != s {
			t.Errorf("validANSI16Color(%q) = %q, want it accepted", s, got)
		}
	}
	for _, s := range []string{"", "01", " 1", "1 ", "-1", "16", "abc", "#001122", "purple"} {
		if got := validANSI16Color(s); got != "" {
			t.Errorf("validANSI16Color(%q) = %q, want rejected to \"\"", s, got)
		}
	}
}

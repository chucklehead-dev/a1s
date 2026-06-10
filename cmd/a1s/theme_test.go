package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/theme"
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
	if active.Accent != "5" {
		t.Errorf("accent = %q, want overridden 5", active.Accent)
	}
	if active.Crumb != "11" {
		t.Errorf("crumb = %q, want overridden 11", active.Crumb)
	}
	// Unset fields keep the built-in defaults.
	if active.Dim != theme.Default.Dim || active.Err != theme.Default.Err {
		t.Errorf("unset fields drifted: dim=%q err=%q", active.Dim, active.Err)
	}

	// Non-ANSI16 values are rejected by validANSI16Color, so the default survives.
	applyTheme(config.Theme{Accent: "purple"})
	if active.Accent != theme.Default.Accent {
		t.Errorf("non-ANSI16 accent should fall back to default, got %q", active.Accent)
	}
	applyTheme(config.Theme{Accent: "#010203"})
	if active.Accent != theme.Default.Accent {
		t.Errorf("hex accent should fall back to default, got %q", active.Accent)
	}

	// An empty theme is identity onto the defaults.
	applyTheme(config.Theme{})
	if active != theme.Default {
		t.Errorf("empty theme should equal theme.Default, got %+v", active)
	}
}

func TestDefaultStyleValueRendersByteIdentical(t *testing.T) {
	savedActive := active
	savedStyles := packageStyles()
	t.Cleanup(func() {
		active = savedActive
		installStyles(savedStyles)
	})

	active = theme.Default
	rebuildStyles(theme.Default)
	m := newTestModel(t)
	before := m.View().Content

	installStyles(m.styles)
	after := m.View().Content
	if after != before {
		t.Fatal("model Styles value should render byte-identically to default global style shims")
	}
}

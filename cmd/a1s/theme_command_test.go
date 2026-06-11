package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// submitPrompt types text into the command prompt and presses enter.
func submitPrompt(m *model, text string) tea.Cmd {
	setResourceTypePrompt(m, text)
	return m.resourceType.update(m, tea.KeyPressMsg{Code: tea.KeyEnter})
}

// TestThemeCommandSwitchesLiveAndPersists drives ":theme catppuccin-mocha"
// from the prompt overlay over the resource list: the live Styles value (and
// every Session copy) rebuilds, the choice persists to config.yaml's skin
// field, and the overlay closes so the new colors are visible.
func TestThemeCommandSwitchesLiveAndPersists(t *testing.T) {
	m := browsing(t)
	_ = m.openTypePalette()

	_ = submitPrompt(&m, "theme catppuccin-mocha")

	if m.cfg.Skin != "catppuccin-mocha" {
		t.Fatalf("cfg.Skin = %q, want catppuccin-mocha", m.cfg.Skin)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Skin != "catppuccin-mocha" {
		t.Errorf("persisted skin = %q, want catppuccin-mocha", stored.Skin)
	}
	mocha, _ := theme.BuiltinSkin("catppuccin-mocha")
	want := theme.FromPalette(mocha.Overlay(theme.Default))
	for label, got := range map[string]string{
		"m.styles":         m.styles.Accent.Render("x"),
		"browse session":   m.browse.Session.Styles.Accent.Render("x"),
		"contexts session": m.contexts.Session.Styles.Accent.Render("x"),
	} {
		if got != want.Accent.Render("x") {
			t.Errorf("%s accent = %q, want the mocha accent %q", label, got, want.Accent.Render("x"))
		}
	}
	if m.help.Styles.ShortKey.Render("x") != want.HotkeyLabel.Render("x") {
		t.Error("help styles did not follow the theme switch")
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want closed after the switch", m.overlay)
	}
	if m.status != "theme set to catppuccin-mocha" {
		t.Errorf("status = %q", m.status)
	}
}

// TestThemeCommandUnknownName: an unknown skin reports the available set and
// changes nothing — live styles, config, and the persisted file all stay put.
func TestThemeCommandUnknownName(t *testing.T) {
	m := browsing(t)
	before := m.styles.Accent.Render("x")

	_ = submitPrompt(&m, "theme no-such-skin")

	if !strings.Contains(m.status, "⚠ unknown theme: no-such-skin") || !strings.Contains(m.status, "catppuccin-mocha") {
		t.Errorf("status = %q, want unknown-theme error listing the available skins", m.status)
	}
	if m.cfg.Skin != "" {
		t.Errorf("cfg.Skin = %q, want unchanged", m.cfg.Skin)
	}
	if got := m.styles.Accent.Render("x"); got != before {
		t.Error("styles changed on an unknown theme name")
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Skin != "" {
		t.Errorf("persisted skin = %q, want none", stored.Skin)
	}
}

// TestThemeCommandBareListsSkins: ":theme" alone (and the :skin alias with a
// name) — the bare form lists, the alias switches.
func TestThemeCommandBareListsSkins(t *testing.T) {
	m := browsing(t)

	_ = submitPrompt(&m, "theme")
	for _, want := range []string{"theme <name>", "catppuccin-latte", "catppuccin-mocha", "default"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("status = %q, want it to contain %q", m.status, want)
		}
	}

	_ = submitPrompt(&m, "skin catppuccin-latte")
	if m.cfg.Skin != "catppuccin-latte" {
		t.Errorf("cfg.Skin = %q, want catppuccin-latte via the skin alias", m.cfg.Skin)
	}

	m.status = ""
	_ = submitPrompt(&m, "theme a b")
	if !strings.Contains(m.status, "theme command expects") {
		t.Errorf("status = %q, want the arity error", m.status)
	}
}

// TestThemeCommandCompletions: the second token completes from built-ins
// plus the user themes/ directory, under both command spellings.
func TestThemeCommandCompletions(t *testing.T) {
	m := browsing(t)
	themes := m.store.ThemesDir()
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themes, "corp.yaml"), []byte("accent: \"5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := completionValues(m.resourceType.promptCompletions(&m, "theme cat"))
	want := []string{"theme catppuccin-latte", "theme catppuccin-mocha"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("completions = %v, want %v", got, want)
	}

	got = completionValues(m.resourceType.promptCompletions(&m, "skin "))
	want = []string{"skin catppuccin-latte", "skin catppuccin-mocha", "skin corp", "skin default"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("alias completions = %v, want %v", got, want)
	}
}

// TestThemeCommandKeepsScopeAccent: a live theme switch must not drop the
// active target's accent override — the accent stays the scope's while the
// rest of the palette (dim here) follows the new skin.
func TestThemeCommandKeepsScopeAccent(t *testing.T) {
	m := scopeAccentModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	if _, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}, "AWS::S3::Bucket", false); !ok {
		t.Fatal("activate east failed")
	}

	if !m.switchSkin("catppuccin-mocha") {
		t.Fatal("switchSkin failed")
	}

	mocha, _ := theme.BuiltinSkin("catppuccin-mocha")
	base := mocha.Overlay(theme.Default)
	wantAccent := base
	wantAccent.Accent = "5" // the east scope accent still wins
	if got, want := m.styles.Accent.Render("x"), theme.FromPalette(wantAccent).Accent.Render("x"); got != want {
		t.Errorf("accent = %q, want the scope accent over the new skin %q", got, want)
	}
	if got, want := m.styles.Dim.Render("x"), theme.FromPalette(base).Dim.Render("x"); got != want {
		t.Errorf("dim = %q, want the new skin's dim %q", got, want)
	}
}

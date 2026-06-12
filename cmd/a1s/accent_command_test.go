package main

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// accentCommandModel is scopeAccentModel activated on the given target with
// the command prompt open, ready for an :accent submission.
func accentCommandModel(t *testing.T, kind config.ScopeKind, id string) model {
	t.Helper()
	m := scopeAccentModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	if _, ok := m.activateTarget(config.ScopeRef{Kind: kind, ID: id}, "AWS::S3::Bucket", false); !ok {
		t.Fatalf("activate %s %s failed", kind, id)
	}
	_ = m.openTypePalette()
	return m
}

// regionScopeAccentInConfig reads a region scope's persisted own accent.
func regionScopeAccentInConfig(t *testing.T, cfg config.Config, id config.RegionScopeID) string {
	t.Helper()
	for _, rs := range cfg.RegionScopes {
		if rs.ID == id {
			return rs.Accent
		}
	}
	t.Fatalf("region scope %q not in config", id)
	return ""
}

// TestAccentCommandSetsScopeAccent drives ":accent 27" on a region scope
// that was inheriting its credential's accent: the scope's OWN config entry
// gains the color (winning over the credential), the live Styles copies
// recolor, the choice persists, and the overlay closes — mirroring :theme.
func TestAccentCommandSetsScopeAccent(t *testing.T) {
	m := accentCommandModel(t, config.ScopeKindRegion, "west")
	assertLiveAccent(t, &m, "#ff0000", "west inherits the credential accent before the command")

	_ = submitPrompt(&m, "accent 27")

	if got := regionScopeAccentInConfig(t, m.cfg, "west"); got != "27" {
		t.Errorf("west accent in config = %q, want 27", got)
	}
	assertLiveAccent(t, &m, "27", "after :accent 27")
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := regionScopeAccentInConfig(t, stored, "west"); got != "27" {
		t.Errorf("persisted west accent = %q, want 27", got)
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want closed after the recolor", m.overlay)
	}
	if m.status != "accent set to 27 for west" {
		t.Errorf("status = %q", m.status)
	}
}

// TestAccentCommandClearFallsBackToCredential: ":accent none" on a scope
// with its own accent clears the config entry and the live theme falls back
// along the activation precedence — the credential's accent, not the theme's.
func TestAccentCommandClearFallsBackToCredential(t *testing.T) {
	m := accentCommandModel(t, config.ScopeKindRegion, "east")
	assertLiveAccent(t, &m, "5", "east's own accent before the command")

	_ = submitPrompt(&m, "accent none")

	if got := regionScopeAccentInConfig(t, m.cfg, "east"); got != "" {
		t.Errorf("east accent in config = %q, want cleared", got)
	}
	assertLiveAccent(t, &m, "#ff0000", "after :accent none (credential fallback)")
	if m.status != "accent cleared for east" {
		t.Errorf("status = %q", m.status)
	}
}

// TestAccentCommandGroupTarget: a group target writes the group's own config
// entry; clearing restores the THEME accent directly — member scope and
// credential accents never bleed through a group.
func TestAccentCommandGroupTarget(t *testing.T) {
	m := accentCommandModel(t, config.ScopeKindGroup, "both")
	assertLiveAccent(t, &m, "94", "group's own accent before the command")

	_ = submitPrompt(&m, "accent #00ff00")
	if got := m.cfg.GroupScopes[0].Accent; got != "#00ff00" {
		t.Errorf("group accent in config = %q, want #00ff00", got)
	}
	assertLiveAccent(t, &m, "#00ff00", "after :accent #00ff00")

	_ = m.openTypePalette()
	_ = submitPrompt(&m, "accent none")
	if got := m.cfg.GroupScopes[0].Accent; got != "" {
		t.Errorf("group accent in config = %q, want cleared", got)
	}
	assertLiveAccent(t, &m, "", "after :accent none (theme accent, no bleed-through)")
}

// TestAccentCommandInvalidColorRejected: an invalid color rejects the
// command with a status notice and persists nothing — deliberately stricter
// than the config-file path, where invalid accents are silently ignored.
func TestAccentCommandInvalidColorRejected(t *testing.T) {
	m := accentCommandModel(t, config.ScopeKindRegion, "east")

	_ = submitPrompt(&m, "accent purple")

	if !strings.Contains(m.status, "⚠ invalid accent color: purple") {
		t.Errorf("status = %q, want the invalid-color rejection", m.status)
	}
	if got := regionScopeAccentInConfig(t, m.cfg, "east"); got != "5" {
		t.Errorf("east accent in config = %q, want untouched 5", got)
	}
	assertLiveAccent(t, &m, "5", "after the rejected command")
}

// TestAccentCommandNeedsActiveTarget: with nothing active the command (set
// and clear alike) is rejected with the prerequisite, and the bare form
// names it too.
func TestAccentCommandNeedsActiveTarget(t *testing.T) {
	m := scopeAccentModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openTypePalette()

	for _, text := range []string{"accent 27", "accent none"} {
		_ = submitPrompt(&m, text)
		if !strings.Contains(m.status, "accent needs an active scope") {
			t.Errorf("status after %q = %q, want the active-scope prerequisite", text, m.status)
		}
	}

	_ = submitPrompt(&m, "accent")
	if !strings.Contains(m.status, "no active scope") {
		t.Errorf("bare status = %q, want the no-active-scope usage", m.status)
	}
}

// TestAccentCommandBareShowsCurrent: the bare form reports the target's own
// accent ("none" when it only inherits), and the arity error names the
// grammar.
func TestAccentCommandBareShowsCurrent(t *testing.T) {
	m := accentCommandModel(t, config.ScopeKindRegion, "east")

	_ = submitPrompt(&m, "accent")
	if !strings.Contains(m.status, "east accent: 5") {
		t.Errorf("status = %q, want the current accent listing", m.status)
	}

	if _, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "west"}, "AWS::S3::Bucket", false); !ok {
		t.Fatal("activate west failed")
	}
	_ = submitPrompt(&m, "accent")
	if !strings.Contains(m.status, "west accent: none") {
		t.Errorf("status = %q, want none for a scope without its own accent", m.status)
	}

	_ = submitPrompt(&m, "accent 27 none")
	if !strings.Contains(m.status, "accent command expects") {
		t.Errorf("status = %q, want the arity error", m.status)
	}
}

// TestAccentCommandCompletions: only the "none" clear token completes —
// colors are freeform — and the first token completes like any built-in.
func TestAccentCommandCompletions(t *testing.T) {
	m := accentCommandModel(t, config.ScopeKindRegion, "east")

	got := completionValues(m.resourceType.promptCompletions(&m, "accent "))
	if want := []string{"accent none"}; !reflect.DeepEqual(got, want) {
		t.Errorf("completions = %v, want %v", got, want)
	}
	got = completionValues(m.resourceType.promptCompletions(&m, "accent n"))
	if want := []string{"accent none"}; !reflect.DeepEqual(got, want) {
		t.Errorf("prefix completions = %v, want %v", got, want)
	}
	if got := m.resourceType.promptCompletions(&m, "accent #ff"); len(got) != 0 {
		t.Errorf("color completions = %v, want none", got)
	}
}

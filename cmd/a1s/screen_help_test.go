package main

// Fullscreen help overlay tests: '?' routing from every surface, the
// exact-prior-surface restore on close (including over an open overlay), the
// in-help toggle, rebind-aware content, and goldens at the standard and a
// narrow width.

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestHelpOpensFromResourceList(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('?'))

	if m.overlay != overlayHelp {
		t.Fatalf("overlay = %v, want overlayHelp", m.overlay)
	}
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want screenResourceList beneath help", m.state)
	}
	out := frame(m)
	// The top sections render above the fold in the viewport.
	for _, want := range []string{"Help", "General", "Resource Table", "CloudWatch & CloudTrail"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help frame missing %q:\n%s", want, out)
		}
	}
	// The full (scrollable) content carries every service section, including the
	// ones now below the fold after the in-surface keys were documented.
	content := m.helpScreenContent()
	for _, want := range []string{"EC2", "Lambda", "S3", "DynamoDB", "SQS"} {
		if !strings.Contains(content, want) {
			t.Fatalf("help content missing %q section", want)
		}
	}
}

func TestHelpOpensFromResourceDetail(t *testing.T) {
	m := browsingWithRows(t)
	m.state = screenResourceDetail
	m.browse.Detail.Reset(sampleIDs[0])

	m = drive(m, hotkey('?'))

	if m.overlay != overlayHelp {
		t.Fatalf("overlay = %v, want overlayHelp", m.overlay)
	}
	m = drive(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone || m.state != screenResourceDetail {
		t.Fatalf("after esc: overlay/state = %v/%v, want none/screenResourceDetail", m.overlay, m.state)
	}
}

func TestHelpOpensFromContextTable(t *testing.T) {
	m := browsing(t)
	_ = m.openContextTable(contexts.TableCredentials)

	m = drive(m, hotkey('?'))

	if m.overlay != overlayHelp {
		t.Fatalf("overlay = %v, want overlayHelp", m.overlay)
	}
	if m.state != screenContextTable {
		t.Fatalf("state = %v, want screenContextTable beneath help", m.state)
	}
	m = drive(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone || m.state != screenContextTable {
		t.Fatalf("after esc: overlay/state = %v/%v, want none/screenContextTable", m.overlay, m.state)
	}
}

// TestHelpRestoresPriorOverlay: help opened over the related modal must
// return to that modal on esc — the exact prior surface, redrawn identically.
func TestHelpRestoresPriorOverlay(t *testing.T) {
	m := browsingWithRows(t)
	m = cacheActiveDetail(m, "bucket-alpha", instanceDetailJSON)
	m = drive(m, hotkey('o'))
	if m.overlay != overlayRelated {
		t.Fatalf("setup: overlay = %v, want overlayRelated", m.overlay)
	}
	before := frame(m)

	m = drive(m, hotkey('?'))
	if m.overlay != overlayHelp {
		t.Fatalf("overlay = %v, want overlayHelp over the related modal", m.overlay)
	}

	m = drive(m, keyName(tea.KeyEscape))
	if m.overlay != overlayRelated {
		t.Fatalf("after esc: overlay = %v, want overlayRelated restored", m.overlay)
	}
	if got := frame(m); got != before {
		t.Fatalf("restored frame differs from the pre-help frame\nbefore:\n%s\nafter:\n%s", before, got)
	}
}

// TestHelpTogglesClosed: ? from within help closes it (both via the overlay
// update path and the global-key toggle).
func TestHelpTogglesClosed(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('?'), hotkey('?'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want overlayNone after toggle", m.overlay)
	}
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want screenResourceList", m.state)
	}
}

func TestHelpClosesOnQ(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('?'), hotkey('q'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want overlayNone after q", m.overlay)
	}
}

// TestHelpContentIsRebindAware: content renders from the live keys.Map, so a
// config rebind shows the user's key, not the default.
func TestHelpContentIsRebindAware(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.Config{Keybindings: map[string][]string{"logs": {"L"}}}
	m := newModel(st, cfg, config.Creds{})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m = withSession(m)
	m.state = screenResourceList

	content := m.helpScreenContent()
	if !strings.Contains(content, "<L>") {
		t.Fatalf("help content missing rebound logs key <L>:\n%s", content)
	}
	if strings.Contains(content, "<l> logs") {
		t.Fatalf("help content still renders the default logs key:\n%s", content)
	}
}

// TestHelpShowsReadOnlyGate: the read-only banner renders only when the gate
// is active.
func TestHelpShowsReadOnlyGate(t *testing.T) {
	m := browsingWithRows(t)
	if got := m.helpScreenContent(); strings.Contains(got, "read-only mode") {
		t.Fatalf("read-only banner shown without the gate:\n%s", got)
	}
	m.readOnly = true
	if got := m.helpScreenContent(); !strings.Contains(got, "mutating actions disabled: read-only mode") {
		t.Fatalf("read-only banner missing with the gate active:\n%s", got)
	}
}

// TestHelpSuppressedWhileTextEntryFocused: ? typed into the resource filter
// goes to the query, not the help overlay.
func TestHelpSuppressedWhileTextEntryFocused(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('/'), keyPress('?', "?"))
	if m.overlay == overlayHelp {
		t.Fatal("'?' while the filter prompt is focused opened help")
	}
	if got := m.browse.Filter.Value(); got != "?" {
		t.Fatalf("filter value = %q, want the typed '?'", got)
	}
}

// TestHelpGoldens pins the help frame at the standard width and a narrow
// width (single-column sections; the second column is never half-drawn).
func TestHelpGoldens(t *testing.T) {
	t.Run("standard", func(t *testing.T) {
		m := drive(browsingWithRows(t), hotkey('?'))
		assertGolden(t, filepath.Join("help", "standard"), frame(m))
	})
	t.Run("narrow", func(t *testing.T) {
		m := browsingWithRows(t)
		m = step(m, tea.WindowSizeMsg{Width: 60, Height: 44})
		m = drive(m, hotkey('?'))
		assertGolden(t, filepath.Join("help", "narrow_60"), frame(m))
	})
	t.Run("readonly", func(t *testing.T) {
		m := browsingWithRows(t)
		m.readOnly = true
		m = drive(m, hotkey('?'))
		assertGolden(t, filepath.Join("help", "readonly"), frame(m))
	})
}

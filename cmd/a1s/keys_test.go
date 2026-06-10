package main

import (
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func keyMsgForBinding(key string) tea.KeyPressMsg {
	switch key {
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	case "ctrl+r":
		return tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	default:
		r := []rune(key)
		if len(r) == 0 {
			return tea.KeyPressMsg{}
		}
		return hotkey(r[0])
	}
}

func TestBuiltinCommandAliasesResolve(t *testing.T) {
	for _, alias := range builtinCommandAliases() {
		if _, ok := builtinCommandByAlias(alias); !ok {
			t.Fatalf("builtin command alias %q is listed but does not resolve", alias)
		}
	}
}

func TestContextAliasesAreNotBuiltinCommands(t *testing.T) {
	for _, alias := range []string{"context", "ctx"} {
		if _, ok := builtinCommandByAlias(alias); ok {
			t.Fatalf("%q should not resolve as a built-in command", alias)
		}
		for _, listed := range builtinCommandAliases() {
			if listed == alias {
				t.Fatalf("%q should not be listed as a built-in command alias", alias)
			}
		}
	}
}

func TestDefaultResourceTypeAliasesDoNotShadowBuiltins(t *testing.T) {
	cfg := config.Config{Version: config.CurrentConfigVersion, ResourceTypeAliases: config.DefaultResourceTypeAliases()}
	if _, issues := cfg.ScopeIndex(builtinCommandAliases()); len(issues) != 0 {
		t.Fatalf("default resource type aliases should not conflict with built-ins: %v", issues)
	}
}

// TestRefreshOverrideReachesDispatch is the regression test for refresh being
// matched by a literal key instead of m.browse.Session.Keys.Refresh: an override must change
// actual behaviour, not just the help hint. With refresh rebound to "x", the new
// key must trigger a refresh (gen bump) and the old default must not.
func TestRefreshOverrideReachesDispatch(t *testing.T) {
	m := browsing(t)
	m.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"refresh": {"x"}})

	before := m.gen
	m = drive(m, keyMsgForBinding("ctrl+r"))
	if m.gen != before {
		t.Errorf("default ctrl+r still refreshed after rebind: gen %d -> %d", before, m.gen)
	}

	m = drive(m, hotkey('x'))
	if m.gen != before+1 {
		t.Errorf("rebound refresh key 'x' did not refresh: gen %d -> %d (want %d)", before, m.gen, before+1)
	}
}

// TestRebindReachesDispatchAllActions generalizes TestRefreshOverrideReachesDispatch
// to the browser overlay-opening global actions: rebinding the action to a fresh
// key must make that key trigger the action AND retire the action's default key.
// That proves each action's dispatch consults the keymap via key.Matches (not a
// literal), so a rebind changes behaviour, not merely the help hint. Refresh is
// covered by TestRefreshOverrideReachesDispatch; grouped errors are covered
// separately because the action is live only after a grouped listing failure.
func TestRebindReachesDispatchAllActions(t *testing.T) {
	cases := []struct {
		action string
		want   overlayKind
	}{
		{"filter", overlayTypePalette},
		{"columns", overlayColumns},
		{"delete", overlayConfirm},
		{"save", overlaySaveExport},
	}
	const rebound = 'X'
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			km := appkeys.Default()
			defField, ok := km.BindingFor(tc.action)
			if !ok {
				t.Fatalf("%s is not a rebindable action", tc.action)
			}
			defKey := defField.Keys()[0]

			// The rebound key triggers the action.
			m := browsingWithRows(t)
			m.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{tc.action: {string(rebound)}})
			if m = drive(m, hotkey(rebound)); m.overlay != tc.want {
				t.Errorf("%s rebound to %q did not open %v (overlay=%v)", tc.action, string(rebound), tc.want, m.overlay)
			}

			// The default key no longer triggers it — the rebind retired it, so
			// dispatch genuinely follows the keymap rather than a hard-coded literal.
			m2 := browsingWithRows(t)
			m2.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{tc.action: {string(rebound)}})
			if m2 = drive(m2, keyMsgForBinding(defKey)); m2.overlay != overlayNone {
				t.Errorf("%s default key %q still opened an overlay after rebind (overlay=%v)", tc.action, defKey, m2.overlay)
			}
		})
	}
}

func TestGroupedErrorsOverrideReachesDispatch(t *testing.T) {
	m := browsing(t)
	m.activeGroupScopeID = "both"
	m.groupBrowse.listingErrors = []listingError{{
		GroupScopeID:  "both",
		RegionScopeID: "east",
		Err:           errStub("denied"),
	}}
	m.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"errors": {"x"}})

	if got := drive(m, hotkey('E')); got.overlay != overlayNone {
		t.Fatalf("default 'E' still opened grouped errors after rebind: overlay=%v", got.overlay)
	}
	if got := drive(m, hotkey('x')); got.overlay != overlayGroupedErrors {
		t.Fatalf("rebound errors key 'x' did not open grouped errors: overlay=%v", got.overlay)
	}
}

package main

import (
	"reflect"
	"strings"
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

// TestKeyMapWithOverridesRebindsKnownAction verifies a known action's bound keys
// are replaced while its help description is preserved.
func TestKeyMapWithOverridesRebindsKnownAction(t *testing.T) {
	base := defaultKeyMap()
	wantDesc := base.Refresh.Help().Desc // capture the default description before override

	got := base.withOverrides(map[string][]string{
		"refresh": {"R", "F5"},
	})

	if keys := got.Refresh.Keys(); !reflect.DeepEqual(keys, []string{"R", "F5"}) {
		t.Errorf("refresh keys = %v, want [R F5]", keys)
	}
	if desc := got.Refresh.Help().Desc; desc != wantDesc {
		t.Errorf("refresh help desc = %q, want preserved %q", desc, wantDesc)
	}
	// The help key-hint should track the first new key.
	if hint := got.Refresh.Help().Key; hint != "R" {
		t.Errorf("refresh help key hint = %q, want %q", hint, "R")
	}
}

// TestKeyMapWithOverridesLeavesOthersDefault verifies that overriding one action
// does not disturb the other bindings.
func TestKeyMapWithOverridesLeavesOthersDefault(t *testing.T) {
	base := defaultKeyMap()
	got := base.withOverrides(map[string][]string{
		"refresh": {"R"},
	})

	if keys := got.Columns.Keys(); !reflect.DeepEqual(keys, base.Columns.Keys()) {
		t.Errorf("columns keys changed = %v, want default %v", keys, base.Columns.Keys())
	}
}

// TestKeyMapWithOverridesIgnoresUnknownAction verifies that an unknown action
// name is silently ignored and leaves the keyMap at defaults.
func TestKeyMapWithOverridesIgnoresUnknownAction(t *testing.T) {
	base := defaultKeyMap()
	got := base.withOverrides(map[string][]string{
		"teleport":    {"x"},
		"not-a-thing": {"y", "z"},
	})

	if !reflect.DeepEqual(got, base) {
		t.Errorf("unknown action names mutated the keyMap; got != default")
	}
}

// TestKeyMapWithOverridesIgnoresEmptyKeyList verifies that a known action with an
// empty key list is ignored rather than unbinding the action.
func TestKeyMapWithOverridesIgnoresEmptyKeyList(t *testing.T) {
	base := defaultKeyMap()
	got := base.withOverrides(map[string][]string{
		"refresh": {},
	})

	if keys := got.Refresh.Keys(); !reflect.DeepEqual(keys, base.Refresh.Keys()) {
		t.Errorf("empty key list mutated refresh = %v, want default %v", keys, base.Refresh.Keys())
	}
}

// TestKeyMapWithOverridesNilIsIdentity verifies that nil/empty overrides return
// the unchanged defaults — the unset-config path must be a no-op.
func TestKeyMapWithOverridesNilIsIdentity(t *testing.T) {
	base := defaultKeyMap()
	if got := base.withOverrides(nil); !reflect.DeepEqual(got, base) {
		t.Errorf("nil overrides changed the keyMap; want identity")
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
// matched by a literal key instead of m.keys.Refresh: an override must change
// actual behaviour, not just the help hint. With refresh rebound to "x", the new
// key must trigger a refresh (gen bump) and the old default must not.
func TestRefreshOverrideReachesDispatch(t *testing.T) {
	m := browsing(t)
	m.keys = defaultKeyMap().withOverrides(map[string][]string{"refresh": {"x"}})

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
			km := defaultKeyMap()
			defField, ok := km.bindingFor(tc.action)
			if !ok {
				t.Fatalf("%s is not a rebindable action", tc.action)
			}
			defKey := defField.Keys()[0]

			// The rebound key triggers the action.
			m := browsingWithRows(t)
			m.keys = defaultKeyMap().withOverrides(map[string][]string{tc.action: {string(rebound)}})
			if m = drive(m, hotkey(rebound)); m.overlay != tc.want {
				t.Errorf("%s rebound to %q did not open %v (overlay=%v)", tc.action, string(rebound), tc.want, m.overlay)
			}

			// The default key no longer triggers it — the rebind retired it, so
			// dispatch genuinely follows the keymap rather than a hard-coded literal.
			m2 := browsingWithRows(t)
			m2.keys = defaultKeyMap().withOverrides(map[string][]string{tc.action: {string(rebound)}})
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
	m.keys = defaultKeyMap().withOverrides(map[string][]string{"errors": {"x"}})

	if got := drive(m, hotkey('E')); got.overlay != overlayNone {
		t.Fatalf("default 'E' still opened grouped errors after rebind: overlay=%v", got.overlay)
	}
	if got := drive(m, hotkey('x')); got.overlay != overlayGroupedErrors {
		t.Fatalf("rebound errors key 'x' did not open grouped errors: overlay=%v", got.overlay)
	}
}

// TestRebindableActionsMatchBindingFor guards the single-source contract: every
// name in rebindableActions must resolve through bindingFor (so validation and
// application agree), bindingFor must reject anything outside the set, and the
// resolved pointers must be distinct fields (no two actions aliasing one binding).
func TestRebindableActionsMatchBindingFor(t *testing.T) {
	km := defaultKeyMap()
	for _, action := range rebindableActions {
		if _, ok := km.bindingFor(action); !ok {
			t.Errorf("rebindableActions lists %q but bindingFor does not resolve it", action)
		}
	}
	if _, ok := km.bindingFor("up"); ok {
		t.Error(`bindingFor resolved "up", which is deliberately not rebindable`)
	}
	if _, ok := km.bindingFor("not-an-action"); ok {
		t.Error("bindingFor resolved an unknown action name")
	}

	// Each action must map to a DISTINCT field: rebinding one action to a unique
	// key must take effect on that action and leave the others untouched (no two
	// actions aliasing the same binding).
	for _, action := range rebindableActions {
		got := defaultKeyMap().withOverrides(map[string][]string{action: {"f12"}})
		field, _ := got.bindingFor(action)
		if hint := field.Help().Key; hint != "f12" {
			t.Errorf("override of %q did not take effect (hint=%q)", action, hint)
		}
		for _, other := range rebindableActions {
			if other == action {
				continue
			}
			of, _ := got.bindingFor(other)
			if of.Help().Key == "f12" {
				t.Errorf("override of %q also changed %q — fields alias", action, other)
			}
		}
	}
}

func TestValidateKeybindings_NilAndEmptyAreClean(t *testing.T) {
	if w := validateKeybindings(nil); w != nil {
		t.Errorf("nil overrides produced warnings: %v", w)
	}
	if w := validateKeybindings(map[string][]string{}); w != nil {
		t.Errorf("empty overrides produced warnings: %v", w)
	}
}

func TestValidateKeybindings_ValidConfigIsClean(t *testing.T) {
	if w := validateKeybindings(map[string][]string{
		"refresh": {"R", "f5"},
		"columns": {"C"},
	}); w != nil {
		t.Errorf("valid overrides produced warnings: %v", w)
	}
}

func TestValidateKeybindings_UnknownAction(t *testing.T) {
	w := validateKeybindings(map[string][]string{"teleport": {"x"}})
	if len(w) != 1 || !strings.Contains(w[0], "unknown action") || !strings.Contains(w[0], "teleport") {
		t.Errorf("want one unknown-action warning naming teleport, got %v", w)
	}
}

func TestValidateKeybindings_EmptyKeyList(t *testing.T) {
	w := validateKeybindings(map[string][]string{"refresh": {}})
	if len(w) != 1 || !strings.Contains(w[0], "no keys") || !strings.Contains(w[0], "refresh") {
		t.Errorf("want one empty-keys warning naming refresh, got %v", w)
	}
}

func TestValidateKeybindings_DuplicateKeyAcrossActions(t *testing.T) {
	// "x" bound to both columns and save.
	w := validateKeybindings(map[string][]string{
		"columns": {"x"},
		"save":    {"x"},
	})
	if len(w) != 1 || !strings.Contains(w[0], "bound to both") {
		t.Fatalf("want one duplicate-key warning, got %v", w)
	}
	if !strings.Contains(w[0], "columns") || !strings.Contains(w[0], "save") {
		t.Errorf("duplicate warning should name both actions, got %q", w[0])
	}
}

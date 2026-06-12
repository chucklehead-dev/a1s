package keys

import (
	"reflect"
	"strings"
	"testing"
)

// TestKeyMapWithOverridesRebindsKnownAction verifies a known action's bound keys
// are replaced while its help description is preserved.
func TestKeyMapWithOverridesRebindsKnownAction(t *testing.T) {
	base := Default()
	wantDesc := base.Refresh.Help().Desc // capture the default description before override

	got := base.WithOverrides(map[string][]string{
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
	base := Default()
	got := base.WithOverrides(map[string][]string{
		"refresh": {"R"},
	})

	if keys := got.Columns.Keys(); !reflect.DeepEqual(keys, base.Columns.Keys()) {
		t.Errorf("columns keys changed = %v, want default %v", keys, base.Columns.Keys())
	}
}

// TestKeyMapWithOverridesIgnoresUnknownAction verifies that an unknown action
// name is silently ignored and leaves the Map at defaults.
func TestKeyMapWithOverridesIgnoresUnknownAction(t *testing.T) {
	base := Default()
	got := base.WithOverrides(map[string][]string{
		"teleport":    {"x"},
		"not-a-thing": {"y", "z"},
	})

	if !reflect.DeepEqual(got, base) {
		t.Errorf("unknown action names mutated the Map; got != default")
	}
}

// TestKeyMapWithOverridesIgnoresEmptyKeyList verifies that a known action with an
// empty key list is ignored rather than unbinding the action.
func TestKeyMapWithOverridesIgnoresEmptyKeyList(t *testing.T) {
	base := Default()
	got := base.WithOverrides(map[string][]string{
		"refresh": {},
	})

	if keys := got.Refresh.Keys(); !reflect.DeepEqual(keys, base.Refresh.Keys()) {
		t.Errorf("empty key list mutated refresh = %v, want default %v", keys, base.Refresh.Keys())
	}
}

// TestKeyMapWithOverridesNilIsIdentity verifies that nil/empty overrides return
// the unchanged defaults — the unset-config path must be a no-op.
func TestKeyMapWithOverridesNilIsIdentity(t *testing.T) {
	base := Default()
	if got := base.WithOverrides(nil); !reflect.DeepEqual(got, base) {
		t.Errorf("nil overrides changed the Map; want identity")
	}
}

// TestRebindableActionsMatchBindingFor guards the single-source contract: every
// name in RebindableActions must resolve through bindingFor (so validation and
// application agree), bindingFor must reject anything outside the set, and the
// resolved pointers must be distinct fields (no two actions aliasing one binding).
func TestRebindableActionsMatchBindingFor(t *testing.T) {
	km := Default()
	for _, action := range RebindableActions {
		if _, ok := km.BindingFor(action); !ok {
			t.Errorf("RebindableActions lists %q but bindingFor does not resolve it", action)
		}
	}
	if _, ok := km.BindingFor("up"); ok {
		t.Error(`bindingFor resolved "up", which is deliberately not rebindable`)
	}
	if _, ok := km.BindingFor("not-an-action"); ok {
		t.Error("bindingFor resolved an unknown action name")
	}

	// Each action must map to a DISTINCT field: rebinding one action to a unique
	// key must take effect on that action and leave the others untouched (no two
	// actions aliasing the same binding).
	for _, action := range RebindableActions {
		got := Default().WithOverrides(map[string][]string{action: {"f12"}})
		field, _ := got.BindingFor(action)
		if hint := field.Help().Key; hint != "f12" {
			t.Errorf("override of %q did not take effect (hint=%q)", action, hint)
		}
		for _, other := range RebindableActions {
			if other == action {
				continue
			}
			of, _ := got.BindingFor(other)
			if of.Help().Key == "f12" {
				t.Errorf("override of %q also changed %q — fields alias", action, other)
			}
		}
	}
}

// TestProduceSharesPlusWithCreate documents the intentional key overload: both
// Produce and Create default to '+'. They never contend because every produce
// site is type-gated (streamable types or a service sub-surface) and resolves
// before the screen's Create handler; everywhere else '+' falls through to
// Create. Produce is independently rebindable from Create.
func TestProduceSharesPlusWithCreate(t *testing.T) {
	base := Default()
	if k := base.Produce.Keys(); !reflect.DeepEqual(k, []string{"+"}) {
		t.Errorf("produce keys = %v, want [+]", k)
	}
	if k := base.Create.Keys(); !reflect.DeepEqual(k, []string{"+"}) {
		t.Errorf("create keys = %v, want [+]", k)
	}
	got := base.WithOverrides(map[string][]string{"produce": {"ctrl+p"}})
	if k := got.Produce.Keys(); !reflect.DeepEqual(k, []string{"ctrl+p"}) {
		t.Errorf("produce rebind = %v, want [ctrl+p]", k)
	}
	if k := got.Create.Keys(); !reflect.DeepEqual(k, []string{"+"}) {
		t.Errorf("create after produce rebind = %v, want unchanged [+]", k)
	}
}

func TestValidateKeybindings_NilAndEmptyAreClean(t *testing.T) {
	if w := Validate(nil); w != nil {
		t.Errorf("nil overrides produced warnings: %v", w)
	}
	if w := Validate(map[string][]string{}); w != nil {
		t.Errorf("empty overrides produced warnings: %v", w)
	}
}

func TestValidateKeybindings_ValidConfigIsClean(t *testing.T) {
	if w := Validate(map[string][]string{
		"refresh": {"R", "f5"},
		"columns": {"C"},
	}); w != nil {
		t.Errorf("valid overrides produced warnings: %v", w)
	}
}

func TestValidateKeybindings_UnknownAction(t *testing.T) {
	w := Validate(map[string][]string{"teleport": {"x"}})
	if len(w) != 1 || !strings.Contains(w[0], "unknown action") || !strings.Contains(w[0], "teleport") {
		t.Errorf("want one unknown-action warning naming teleport, got %v", w)
	}
}

func TestValidateKeybindings_EmptyKeyList(t *testing.T) {
	w := Validate(map[string][]string{"refresh": {}})
	if len(w) != 1 || !strings.Contains(w[0], "no keys") || !strings.Contains(w[0], "refresh") {
		t.Errorf("want one empty-keys warning naming refresh, got %v", w)
	}
}

func TestValidateKeybindings_DuplicateKeyAcrossActions(t *testing.T) {
	// "x" bound to both columns and save.
	w := Validate(map[string][]string{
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

package main

// Read-only mode gates the AWS-mutating entry points (create/edit/delete) at
// the dispatch level in handleGlobalKeys, leaving browsing, export, and
// prefetch untouched. These tests drive each entry point with m.readOnly set
// and assert the gate: no overlay opens, no command fires, and the status
// notice appears.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

const readOnlyStatus = "⚠ read-only mode"

func TestReadOnlyGatesCreateFromList(t *testing.T) {
	m := browsingWithRows(t)
	m.readOnly = true

	cmd, handled := m.handleGlobalKeys(hotkey('+'))

	if !handled {
		t.Fatal("create key should be consumed by the read-only gate")
	}
	if cmd != nil {
		t.Fatal("create should not start any flow in read-only mode")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none", m.overlay)
	}
	if m.status != readOnlyStatus {
		t.Fatalf("status = %q, want %q", m.status, readOnlyStatus)
	}
}

func TestReadOnlyGatesEditFromListAndDetail(t *testing.T) {
	for _, state := range []screen{screenResourceList, screenResourceDetail} {
		m := browsingWithRows(t)
		m.state = state
		m.readOnly = true

		cmd, handled := m.handleGlobalKeys(hotkey('e'))

		if !handled || cmd != nil {
			t.Fatalf("state %v: edit gate = (handled %v, cmd %v), want handled with nil cmd", state, handled, cmd)
		}
		if m.overlay != overlayNone || m.state != state {
			t.Fatalf("state %v: overlay/state changed to %v/%v", state, m.overlay, m.state)
		}
		if m.status != readOnlyStatus {
			t.Fatalf("state %v: status = %q, want %q", state, m.status, readOnlyStatus)
		}
	}
}

func TestReadOnlyGatesDeleteFromListAndDetail(t *testing.T) {
	for _, state := range []screen{screenResourceList, screenResourceDetail} {
		m := browsingWithRows(t)
		m.state = state
		m.readOnly = true

		cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		if !handled || cmd != nil {
			t.Fatalf("state %v: delete gate = (handled %v, cmd %v), want handled with nil cmd", state, handled, cmd)
		}
		if m.overlay != overlayNone {
			t.Fatalf("state %v: overlay = %v, want none (no confirm opened)", state, m.overlay)
		}
		if m.status != readOnlyStatus {
			t.Fatalf("state %v: status = %q, want %q", state, m.status, readOnlyStatus)
		}
	}
}

func TestReadOnlyGatesTagEditorFromList(t *testing.T) {
	m := browsingWithRows(t)
	m.readOnly = true

	cmd, handled := m.handleGlobalKeys(hotkey('T'))

	if !handled || cmd != nil {
		t.Fatalf("tag gate = (handled %v, cmd %v), want handled with nil cmd", handled, cmd)
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none (no tag editor opened)", m.overlay)
	}
	if m.status != readOnlyStatus {
		t.Fatalf("status = %q, want %q", m.status, readOnlyStatus)
	}
}

// Export and prefetch never mutate AWS, so read-only mode leaves them alone.
func TestReadOnlyAllowsExport(t *testing.T) {
	m := browsingWithRows(t)
	m.readOnly = true

	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	if !handled {
		t.Fatal("ctrl+s should still be handled in read-only mode")
	}
	if m.overlay != overlaySaveExport {
		t.Fatalf("overlay = %v, want save/export", m.overlay)
	}
}

func TestReadOnlyAllowsPrefetch(t *testing.T) {
	m := browsing(t)
	next := "more"
	m = step(m, browse.PageMsg{
		Stamp:     m.currentStamp(),
		IDs:       []string{"bucket-a"},
		Props:     []string{`{"Arn":"arn:a"}`},
		NextToken: &next,
	})
	m.browse.List.Loading = false
	m.readOnly = true

	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Text: "P"})

	if !handled || cmd == nil {
		t.Fatalf("prefetch = (handled %v, cmd %v), want handled with next-page command", handled, cmd)
	}
	if !m.browse.List.FillAll {
		t.Fatal("prefetch should arm fill-all mode in read-only mode")
	}
}

// Browsing and cancel paths are unaffected: the filter overlay still opens.
func TestReadOnlyAllowsFilter(t *testing.T) {
	m := browsingWithRows(t)
	m.readOnly = true

	_, handled := m.handleGlobalKeys(hotkey('/'))

	if !handled {
		t.Fatal("/ should still open the filter in read-only mode")
	}
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want resource filter", m.overlay)
	}
}

func TestMutationKeysOpenFlowsWithoutReadOnly(t *testing.T) {
	// Sanity inverse: with read-only off, delete reaches its confirm overlay
	// (create/edit coverage lives in their own flow tests).
	m := browsingWithRows(t)

	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

	if !handled {
		t.Fatal("ctrl+d should be handled")
	}
	if m.overlay != overlayConfirm {
		t.Fatalf("overlay = %v, want delete confirm", m.overlay)
	}
	if m.status == readOnlyStatus {
		t.Fatalf("status = %q, must not be the read-only notice", m.status)
	}
}

// resolveReadOnly: the --readonly flag wins over the readOnly: config key, but
// only when explicitly set.
func TestResolveReadOnlyPrecedence(t *testing.T) {
	changed := func(set bool) func(string) bool {
		return func(name string) bool { return set && name == "readonly" }
	}
	cases := []struct {
		name    string
		config  bool
		flag    bool
		flagSet bool
		want    bool
	}{
		{"unset flag keeps config false", false, false, false, false},
		{"unset flag keeps config true", true, false, false, true},
		{"set flag enables", false, true, true, true},
		{"explicit --readonly=false overrides config", true, false, true, false},
	}
	for _, c := range cases {
		if got := resolveReadOnly(c.config, c.flag, changed(c.flagSet)); got != c.want {
			t.Errorf("%s: resolveReadOnly(%v, %v, set=%v) = %v, want %v", c.name, c.config, c.flag, c.flagSet, got, c.want)
		}
	}
}

// The resolved read-only value reaches the model through the runtime, and the
// persisted config key alone enables it.
func TestReadOnlyConfigKeyReachesModel(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m := newModel(st, config.Config{ReadOnly: true}, config.Creds{})
	if !m.readOnly {
		t.Fatal("model.readOnly = false, want true from config readOnly key")
	}
}

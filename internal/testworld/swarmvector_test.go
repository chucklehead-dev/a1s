package testworld

import "testing"

// The fixtures pin the Go port to vectors derived by executing the
// TypeScript implementation (node, tests/bombadil/lib/swarm.ts algorithm)
// for the same seeds. If either side changes, this test catches the drift.
func TestRollActionVectorMatchesTypeScript(t *testing.T) {
	fixtures := map[uint32]SwarmActionVector{
		3:  {ResizeTerminal: false, GenericNavigation: true, BrowserReadOnlyActions: true, OverlayActions: true, PickerInput: false, WriteCancelEntrypoints: true},
		7:  {ResizeTerminal: true, GenericNavigation: true, BrowserReadOnlyActions: false, OverlayActions: false, PickerInput: false, WriteCancelEntrypoints: true},
		19: {ResizeTerminal: true, GenericNavigation: true, BrowserReadOnlyActions: true, OverlayActions: false, PickerInput: false, WriteCancelEntrypoints: true},
		23: {ResizeTerminal: true, GenericNavigation: true, BrowserReadOnlyActions: false, OverlayActions: true, PickerInput: true, WriteCancelEntrypoints: true},
	}
	for seed, want := range fixtures {
		if got := RollActionVector(seed, false); got != want {
			t.Errorf("seed %d vector = %+v, want %+v", seed, got, want)
		}
	}
}

func TestRollActionVectorNormalizes(t *testing.T) {
	// Seed 11 draws every group false; the driver constraint must force
	// genericNavigation on (matching the TS normalization).
	v := RollActionVector(11, false)
	if !v.GenericNavigation {
		t.Errorf("seed 11 vector = %+v, want forced genericNavigation", v)
	}
	if v.ResizeTerminal || v.BrowserReadOnlyActions || v.OverlayActions || v.PickerInput || v.WriteCancelEntrypoints {
		t.Errorf("seed 11 vector = %+v, want all other groups off", v)
	}

	// noResize must clear the resize group regardless of the draw.
	if v := RollActionVector(7, true); v.ResizeTerminal {
		t.Errorf("noResize vector = %+v, want resize off", v)
	}
}

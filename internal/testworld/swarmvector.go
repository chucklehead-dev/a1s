package testworld

// SwarmActionVector mirrors the action-group subset drawn per Bombadil swarm
// run (tests/bombadil/lib/swarm.ts). Field order matters: it is the flip
// order of the PRNG draw.
type SwarmActionVector struct {
	ResizeTerminal         bool `json:"resizeTerminal"`
	GenericNavigation      bool `json:"genericNavigation"`
	BrowserReadOnlyActions bool `json:"browserReadOnlyActions"`
	OverlayActions         bool `json:"overlayActions"`
	PickerInput            bool `json:"pickerInput"`
	WriteCancelEntrypoints bool `json:"writeCancelEntrypoints"`
}

// mulberry32 is a bit-exact port of the PRNG in tests/bombadil/lib/swarm.ts:
// JS Math.imul and >>> on Int32 bit patterns are equivalent to uint32
// arithmetic, so the same seed draws the same vector in both languages.
func mulberry32(seed uint32) func() float64 {
	a := seed
	return func() float64 {
		a += 0x6d2b79f5
		t := a
		t = (t ^ (t >> 15)) * (t | 1)
		t ^= t + (t^(t>>7))*(t|61)
		return float64(t^(t>>14)) / 4294967296
	}
}

// RollActionVector re-derives a run's action subset from its recorded
// actionSeed — the Go twin of rollActionVector in tests/bombadil/lib/swarm.ts
// (keep them in lockstep; swarmvector_test.go pins shared fixtures). The
// trigger/suppressor miner uses it so runs need no extra artifacts beyond
// run-identity.json.
func RollActionVector(seed uint32, noResize bool) SwarmActionVector {
	rand := mulberry32(seed)
	flip := func() bool { return rand() < 0.5 }
	v := SwarmActionVector{
		ResizeTerminal:         flip(),
		GenericNavigation:      flip(),
		BrowserReadOnlyActions: flip(),
		OverlayActions:         flip(),
		PickerInput:            flip(),
		WriteCancelEntrypoints: flip(),
	}
	if noResize {
		v.ResizeTerminal = false
	}
	if !v.GenericNavigation && !v.BrowserReadOnlyActions && !v.OverlayActions && !v.PickerInput {
		v.GenericNavigation = true
	}
	return v
}

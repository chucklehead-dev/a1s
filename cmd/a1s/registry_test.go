package main

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
)

// TestEveryOverlayKindIsRegistered guards the registry's single-registration
// promise: every overlayKind must have an entry carrying its routing AND its
// render policy, so adding an overlay cannot silently render with the wrong
// composition (the failure mode when render modes lived as if-chains in
// shell_view.go).
func TestEveryOverlayKindIsRegistered(t *testing.T) {
	for k := overlayNone + 1; k < overlayKindEnd; k++ {
		e, ok := overlayRegistry[k]
		if !ok {
			t.Errorf("overlayKind %d has no overlayRegistry entry", k)
			continue
		}
		if e.get == nil {
			t.Errorf("overlayKind %d entry has no get accessor", k)
		}
		if e.label == "" {
			t.Errorf("overlayKind %d entry has no header badge label", k)
		}
		if e.render == overlayRenderPrompt && e.prompt == nil {
			t.Errorf("overlayKind %d is prompt-rendered but has no prompt closure", k)
		}
		if e.render != overlayRenderPrompt && e.prompt != nil {
			t.Errorf("overlayKind %d sets a prompt closure but is not prompt-rendered", k)
		}
	}
	if got, want := len(overlayRegistry), int(overlayKindEnd)-1; got != want {
		t.Errorf("overlayRegistry has %d entries, want %d (every kind except overlayNone)", got, want)
	}
}

// TestEveryContextModeIsRegistered guards the context table's mode registry:
// every modal mode must carry routing AND rendering, while table mode (the
// underlying surface the modes interpose on) must stay unregistered so it
// keeps the default update/size/view arms.
func TestEveryContextModeIsRegistered(t *testing.T) {
	if _, ok := contexts.RegisteredMode(contexts.TableModeTable); ok {
		t.Error("contexts.TableModeTable must not have a registry entry (it is the base table)")
	}
	for mode := contexts.TableModeTable + 1; mode < contexts.TableModeEnd; mode++ {
		e, ok := contexts.RegisteredMode(mode)
		if !ok {
			t.Errorf("contexts.TableMode %d has no registry entry", mode)
			continue
		}
		if e.Update == nil {
			t.Errorf("contexts.TableMode %d entry has no update handler", mode)
		}
		if e.PromptView == nil {
			t.Errorf("contexts.TableMode %d entry has no promptView (modal modes must render something)", mode)
		}
	}
	if got, want := contexts.RegisteredModeCount(), int(contexts.TableModeEnd)-1; got != want {
		t.Errorf("contextModeRegistry has %d entries, want %d", got, want)
	}
}

func TestEveryScreenIsRegistered(t *testing.T) {
	for s := screen(0); s < screenEnd; s++ {
		e, ok := screenRegistry[s]
		if !ok {
			t.Errorf("screen %d has no screenRegistry entry", s)
			continue
		}
		if e.get == nil {
			t.Errorf("screen %d entry has no get accessor", s)
		}
	}
	if got, want := len(screenRegistry), int(screenEnd); got != want {
		t.Errorf("screenRegistry has %d entries, want %d", got, want)
	}
}

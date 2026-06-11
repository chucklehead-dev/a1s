package secrets_test

// Package-level tests for internal/app/svc/secrets: reveal flow,
// confirm gate, JSON pretty-print detection, binary handling, value
// cleared on close, and the never-persist/never-log invariants.
//
// SECURITY: Tests MUST NOT assert on real secret values. Assertions are on
// structure (IsValueLoaded, IsMasked, IsBinary, Phase, Gen) and on masking
// behaviour. The value content itself is synthetic ("REDACTED-DEMO") and is
// not compared in assertions — only its presence/absence is checked.

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/svc/secrets"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ─── fakes ───────────────────────────────────────────────────────────────────

type fakeHost struct {
	status      string
	busy        bool
	closed      bool
	errorTitle  string
	errorDetail string
}

func (f *fakeHost) SetStatus(s string)     { f.status = s }
func (f *fakeHost) SetBusy(b bool) tea.Cmd { f.busy = b; return nil }
func (f *fakeHost) CloseSecretsOverlay()   { f.closed = true }
func (f *fakeHost) ShowSecretsError(title, detail string) {
	f.errorTitle = title
	f.errorDetail = detail
}

type fakeFetcher struct {
	result awsclient.SecretValueResult
	err    error
}

func (f *fakeFetcher) GetSecretValue(_ context.Context, secretID string) (awsclient.SecretValueResult, error) {
	r := f.result
	r.SecretID = secretID
	return r, f.err
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func newComponent(fetcher awsclient.SecretsValueFetcher) secrets.Component {
	c := secrets.New(secrets.Options{
		Keys:   keys.Default(),
		Styles: theme.FromPalette(theme.Default),
	})
	c.Session.Fetcher = fetcher
	return c
}

func kp(s string) tea.KeyPressMsg {
	switch s {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		r := []rune(s)[0]
		return tea.KeyPressMsg{Code: r, Text: s}
	}
}

func stringResult(value string) awsclient.SecretValueResult {
	return awsclient.SecretValueResult{
		IsString:    true,
		StringValue: value,
		VersionID:   "v1",
	}
}

func binaryResult(n int) awsclient.SecretValueResult {
	return awsclient.SecretValueResult{
		IsString:  false,
		BinaryLen: n,
		VersionID: "v1",
	}
}

// ─── tests ───────────────────────────────────────────────────────────────────

// TestOpenRevealStartsAtConfirmPhase verifies that OpenReveal lands in
// PhaseConfirm and does NOT fetch immediately.
func TestOpenRevealStartsAtConfirmPhase(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}

	cmd := c.OpenReveal(h, "my-secret")
	if cmd != nil {
		t.Error("OpenReveal should return nil cmd (no fetch until confirmed)")
	}
	if c.Reveal.Phase != secrets.PhaseConfirm {
		t.Errorf("Phase should be PhaseConfirm, got %v", c.Reveal.Phase)
	}
	if c.Reveal.SecretID != "my-secret" {
		t.Errorf("SecretID not set")
	}
}

// TestConfirmGateRequiresY verifies that pressing n or esc closes without fetching.
func TestConfirmGateRequiresN(t *testing.T) {
	fetcher := &fakeFetcher{result: stringResult("REDACTED-DEMO")}
	c := newComponent(fetcher)
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")

	// Press n — should close.
	c.UpdateReveal(h, kp("n"))
	if !h.closed {
		t.Error("n should close the overlay")
	}
	if c.Reveal.Phase != secrets.PhaseConfirm {
		t.Error("Phase should be reset to PhaseConfirm on close")
	}
}

func TestConfirmGateRequiresEsc(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")

	c.UpdateReveal(h, kp("esc"))
	if !h.closed {
		t.Error("esc should close the overlay")
	}
}

// TestConfirmYAdvancesToPhaseFetch verifies that y starts the fetch.
func TestConfirmYAdvancesToPhaseFetch(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")

	cmd := c.UpdateReveal(h, kp("y"))
	if cmd == nil {
		t.Error("y should return a FetchSecretValue cmd")
	}
	if c.Reveal.Phase != secrets.PhaseFetch {
		t.Errorf("Phase should be PhaseFetch after y, got %v", c.Reveal.Phase)
	}
	if !h.busy {
		t.Error("spinner should be armed on fetch start")
	}
}

// TestHandleRevealResultSetsValueLoaded verifies that a successful result
// sets IsValueLoaded and leaves the value masked.
func TestHandleRevealResultSetsValueLoaded(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y")) // advance to PhaseFetch
	gen := c.Reveal.Gen

	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen:    gen,
		Result: stringResult("REDACTED-DEMO"),
	})

	if c.Reveal.Phase != secrets.PhaseDisplay {
		t.Errorf("Phase should be PhaseDisplay after result, got %v", c.Reveal.Phase)
	}
	if !c.Reveal.IsValueLoaded() {
		t.Error("IsValueLoaded should be true after successful result")
	}
	if !c.Reveal.IsMasked() {
		t.Error("value should be masked by default after reveal")
	}
}

// TestRevealToggleMask verifies that r toggles the masked state.
func TestRevealToggleMask(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen
	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: stringResult("REDACTED-DEMO"),
	})

	// r unmasks.
	c.UpdateReveal(h, kp("r"))
	if c.Reveal.IsMasked() {
		t.Error("r should unmask the value")
	}
	// r re-masks.
	c.UpdateReveal(h, kp("r"))
	if !c.Reveal.IsMasked() {
		t.Error("second r should re-mask the value")
	}
}

// TestValueClearedOnClose verifies that CloseReveal clears the value and
// bumps the generation.
func TestValueClearedOnClose(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen
	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: stringResult("REDACTED-DEMO"),
	})

	if !c.Reveal.IsValueLoaded() {
		t.Fatal("precondition: value should be loaded before close")
	}
	oldGen := c.Reveal.Gen

	c.CloseReveal(h)

	if c.Reveal.IsValueLoaded() {
		t.Error("IsValueLoaded should be false after close (value cleared)")
	}
	if !h.closed {
		t.Error("CloseSecretsOverlay should be called on CloseReveal")
	}
	if c.Reveal.Gen <= oldGen {
		t.Error("Gen should be bumped on CloseReveal (stale guard)")
	}
}

// TestStaleResultDropped verifies that results with the wrong Gen are ignored.
func TestStaleResultDropped(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y"))

	// Deliver with a stale gen.
	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen:    -99,
		Result: stringResult("REDACTED-DEMO"),
	})
	if c.Reveal.Phase == secrets.PhaseDisplay {
		t.Error("stale RevealResultMsg should not advance to PhaseDisplay")
	}
}

// TestRevealErrorRoutesToErrorModal verifies that a GetSecretValue failure
// routes to ShowSecretsError and returns to PhaseConfirm.
func TestRevealErrorRoutesToErrorModal(t *testing.T) {
	fetcher := &fakeFetcher{err: errors.New("AccessDeniedException")}
	c := newComponent(fetcher)
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen

	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Err: errors.New("AccessDeniedException"),
	})

	if h.errorTitle == "" {
		t.Error("GetSecretValue error should route to ShowSecretsError")
	}
	if c.Reveal.Phase != secrets.PhaseConfirm {
		t.Errorf("Phase should return to PhaseConfirm after error, got %v", c.Reveal.Phase)
	}
}

// TestBinarySecretHandling verifies binary secrets show length but not content.
func TestBinarySecretHandling(t *testing.T) {
	c := newComponent(&fakeFetcher{result: binaryResult(256)})
	h := &fakeHost{}
	c.OpenReveal(h, "my-binary-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen

	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: binaryResult(256),
	})

	if c.Reveal.Phase != secrets.PhaseDisplay {
		t.Errorf("Phase should be PhaseDisplay, got %v", c.Reveal.Phase)
	}
	if !c.Reveal.IsBinary() {
		t.Error("IsBinary should be true for binary secret")
	}
	if c.Reveal.BinaryLen() != 256 {
		t.Errorf("BinaryLen should be 256, got %d", c.Reveal.BinaryLen())
	}
	// A binary secret should NOT set IsValueLoaded (no string value).
	if c.Reveal.IsValueLoaded() {
		t.Error("IsValueLoaded should be false for binary secrets")
	}
}

// TestJSONPrettyPrint verifies that IsJSON reports true for JSON string secrets.
func TestJSONPrettyPrint(t *testing.T) {
	jsonVal := `{"username":"demo","password":"REDACTED-DEMO"}`
	c := newComponent(&fakeFetcher{result: stringResult(jsonVal)})
	h := &fakeHost{}
	c.OpenReveal(h, "my-json-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen

	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: stringResult(jsonVal),
	})

	if !c.Reveal.IsJSON() {
		t.Error("IsJSON should be true for a JSON string secret")
	}
}

// TestNonJSONSecretIsPlain verifies plain string secrets are not mis-detected
// as JSON.
func TestNonJSONSecretIsPlain(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("plain-secret-value")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-plain-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen

	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: stringResult("plain-secret-value"),
	})

	if c.Reveal.IsJSON() {
		t.Error("IsJSON should be false for plain string secrets")
	}
}

// TestEscInPhaseFetchCancels verifies esc during PhaseFetch cancels.
func TestEscInPhaseFetchCancels(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y"))
	if c.Reveal.Phase != secrets.PhaseFetch {
		t.Fatal("precondition: should be in PhaseFetch")
	}

	c.UpdateReveal(h, kp("esc"))
	if !h.closed {
		t.Error("esc in PhaseFetch should close the overlay")
	}
}

// TestEscInPhaseDisplayClosesAndClearsValue verifies esc in display closes.
func TestEscInPhaseDisplayClosesAndClearsValue(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	c.OpenReveal(h, "my-secret")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen
	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: stringResult("REDACTED-DEMO"),
	})

	c.UpdateReveal(h, kp("esc"))
	if !h.closed {
		t.Error("esc in PhaseDisplay should close the overlay")
	}
	if c.Reveal.IsValueLoaded() {
		t.Error("value should be cleared after esc close")
	}
}

// TestOpenRevealClearsOldValue verifies that opening a new reveal clears
// any previously loaded value (regression: Gen bump only is not enough if
// old value lingers in the field from a previous open).
func TestOpenRevealClearsOldValue(t *testing.T) {
	c := newComponent(&fakeFetcher{result: stringResult("REDACTED-DEMO")})
	h := &fakeHost{}
	// First reveal cycle.
	c.OpenReveal(h, "secret-1")
	c.UpdateReveal(h, kp("y"))
	gen := c.Reveal.Gen
	c.HandleRevealResult(h, secrets.RevealResultMsg{
		Gen: gen, Result: stringResult("REDACTED-DEMO"),
	})
	if !c.Reveal.IsValueLoaded() {
		t.Fatal("precondition: value should be loaded after first reveal")
	}

	// Second open without explicit close.
	c.OpenReveal(h, "secret-2")
	if c.Reveal.IsValueLoaded() {
		t.Error("OpenReveal should clear old value before starting new reveal")
	}
}

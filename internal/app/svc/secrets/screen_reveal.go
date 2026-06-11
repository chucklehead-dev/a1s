package secrets

// RevealScreen is the Secrets Manager value-reveal surface. It drives a
// state machine through three phases:
//
//	PhaseConfirm  — confirm gate: "reveal secret value? it will display in
//	                the terminal" (y/n). This gate is always shown regardless
//	                of read-only mode (the confirm gate stays even for reads).
//	PhaseFetch    — GetSecretValue is in flight (spinner active).
//	PhaseDisplay  — the value is shown; masked by default (•••), r to reveal.
//
// SECURITY INVARIANTS (enforced here):
//   - value is set ONLY in HandleRevealResult (from PhaseFetch state).
//   - value is cleared IMMEDIATELY in CloseReveal (generation bump + zero).
//   - value is NEVER logged (the field must not appear in log.Printf calls).
//   - Tests must not assert on real secret values; use structure/masking only.

import (
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Phase is the reveal surface's interaction step.
type Phase int

const (
	// PhaseConfirm: the confirm prompt ("reveal? y/n") is shown.
	PhaseConfirm Phase = iota
	// PhaseFetch: GetSecretValue is in flight (spinner active).
	PhaseFetch
	// PhaseDisplay: the value is displayed in the view.
	PhaseDisplay
)

// RevealScreen is the full Secrets Manager reveal surface state.
// Embedded in Component.
type RevealScreen struct {
	// Gen is bumped on every open/close so stale async results are dropped.
	Gen int
	// Phase drives which sub-view is shown.
	Phase Phase
	// SecretID is the identifier of the secret being revealed.
	SecretID string

	// value holds the secret material. It is:
	//   - set ONLY in HandleRevealResult when Gen matches
	//   - cleared in CloseReveal (Gen bump zeroes this field)
	//   - NEVER logged anywhere in the cluster or its host
	//   - NEVER written to disk or golden files
	// Keep this field lowercase so it does not appear in fmt.Sprintf("%+v").
	value string
	// masked controls whether the value is shown (false) or replaced with
	// bullets (true). Default true (masked on load, r to reveal).
	masked bool
	// isString indicates the secret is a string type (vs binary).
	isString bool
	// binaryLen is the byte count when isString is false.
	binaryLen int
	// versionID from the API response.
	versionID string
	// errMsg holds a non-fatal display message for errors surfaced in the view.
	errMsg string

	// Dimensions for view rendering.
	w, h int
}

// NewRevealScreen returns a zero-value RevealScreen.
func NewRevealScreen() RevealScreen {
	return RevealScreen{}
}

// SetSize propagates the container dimensions so View can lay out.
func (s *RevealScreen) SetSize(w, h int) { s.w, s.h = w, h }

// Focused reports whether any text input is focused (always false: the
// reveal surface has no text inputs, so global hotkeys are never suppressed).
func (s *RevealScreen) Focused() bool { return false }

// IsValueLoaded reports whether a revealed value is currently held in memory.
// Used by tests to assert structure without touching the value.
func (s *RevealScreen) IsValueLoaded() bool {
	return s.Phase == PhaseDisplay && s.isString && len(s.value) > 0
}

// IsMasked reports whether the value is currently masked (bullets).
func (s *RevealScreen) IsMasked() bool { return s.masked }

// IsBinary reports whether the loaded value is binary (not a string).
func (s *RevealScreen) IsBinary() bool { return !s.isString && s.binaryLen > 0 }

// BinaryLen returns the byte-count for a binary secret (0 for string secrets).
func (s *RevealScreen) BinaryLen() int { return s.binaryLen }

// IsJSON reports whether the revealed string value is valid JSON. Used to
// decide between plain display and shape-detector pretty-print.
func (s *RevealScreen) IsJSON() bool {
	if !s.isString || s.value == "" {
		return false
	}
	return json.Valid([]byte(s.value))
}

// OpenReveal starts the reveal flow for secretID at the confirm phase.
// Returns a nil tea.Cmd (no async work until the operator confirms).
func (c *Component) OpenReveal(h Host, secretID string) tea.Cmd {
	s := &c.Reveal
	s.Gen++
	s.Phase = PhaseConfirm
	s.SecretID = secretID
	s.value = ""
	s.masked = true
	s.isString = false
	s.binaryLen = 0
	s.versionID = ""
	s.errMsg = ""
	h.SetStatus("")
	return nil
}

// CloseReveal tears down: bumps generation, clears the value, closes overlay.
// The Gen bump ensures any in-flight RevealResultMsg is dropped on arrival.
func (c *Component) CloseReveal(h Host) {
	s := &c.Reveal
	s.Gen++
	s.Phase = PhaseConfirm
	// Zero the value field immediately on close so the secret is not
	// retained in memory past the overlay lifetime.
	s.value = ""
	s.masked = true
	s.isString = false
	s.binaryLen = 0
	h.SetBusy(false)
	h.CloseSecretsOverlay()
}

// HandleRevealResult processes the GetSecretValue response.
//
// SECURITY: sets s.value from the result. The value is cleared on CloseReveal.
// This method MUST NOT log the result value.
func (c *Component) HandleRevealResult(h Host, msg RevealResultMsg) tea.Cmd {
	s := &c.Reveal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		s.Phase = PhaseConfirm
		h.ShowSecretsError("Secret reveal failed", msg.Err.Error())
		return nil
	}
	// Store the value — cleared on CloseReveal.
	s.isString = msg.Result.IsString
	s.binaryLen = msg.Result.BinaryLen
	s.versionID = msg.Result.VersionID
	if msg.Result.IsString {
		s.value = msg.Result.StringValue
	}
	s.masked = true // always start masked
	s.Phase = PhaseDisplay
	if msg.Result.IsString {
		h.SetStatus("Secret loaded — value masked by default. Press r to reveal/re-mask.")
	} else {
		h.SetStatus(fmt.Sprintf("Secret loaded — binary, %d bytes. Press esc to close.", msg.Result.BinaryLen))
	}
	return nil
}

// UpdateReveal routes key messages to the active phase.
func (c *Component) UpdateReveal(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Reveal
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch s.Phase {
	case PhaseConfirm:
		return c.updateConfirm(h, km)
	case PhaseFetch:
		// Only esc to cancel while fetching.
		if km.String() == "esc" {
			c.CloseReveal(h)
			h.SetStatus("Secret reveal cancelled")
		}
		return nil
	case PhaseDisplay:
		return c.updateDisplay(h, km)
	}
	return nil
}

func (c *Component) updateConfirm(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Reveal
	switch km.String() {
	case "y", "Y":
		// Operator confirmed; start fetching.
		s.Phase = PhaseFetch
		return tea.Batch(
			h.SetBusy(true),
			FetchSecretValueCmd(c.Session.Fetcher, s.Gen, s.SecretID),
		)
	case "n", "N", "esc":
		c.CloseReveal(h)
		h.SetStatus("Secret reveal cancelled")
		return nil
	}
	return nil
}

func (c *Component) updateDisplay(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Reveal
	switch km.String() {
	case "r":
		// Toggle mask.
		s.masked = !s.masked
		if s.masked {
			h.SetStatus("Secret value re-masked.")
		} else {
			h.SetStatus("Secret value revealed — press r to re-mask or esc to close.")
		}
	case "esc":
		c.CloseReveal(h)
	}
	return nil
}

// HelpBindings returns the context-appropriate help bindings for the reveal
// overlay. Used by the registry adapter to populate the help footer.
func (c *Component) HelpBindings() []string {
	s := &c.Reveal
	switch s.Phase {
	case PhaseConfirm:
		return []string{"y confirm", "n/esc cancel"}
	case PhaseFetch:
		return []string{"esc cancel"}
	case PhaseDisplay:
		if s.isString {
			return []string{"r reveal/mask", "esc close"}
		}
		return []string{"esc close"}
	}
	return nil
}

// renderValue formats the value for display. For JSON, pretty-prints the
// document (shape-detector expansion). For binary, shows a summary line.
// When masked, the value is replaced with bullets.
//
// SECURITY: this function touches s.value. It must not log or persist it.
func (s *RevealScreen) renderValue() string {
	if !s.isString {
		return fmt.Sprintf("[binary, %d bytes — raw content not shown]", s.binaryLen)
	}
	if s.masked {
		return strings.Repeat("•", min(len(s.value), 40)) + " (masked — press r to reveal)"
	}
	if s.value == "" {
		return "(empty string value)"
	}
	// Try JSON pretty-print (shape-detector expansion path).
	var parsed any
	if err := json.Unmarshal([]byte(s.value), &parsed); err == nil {
		out, err := json.MarshalIndent(parsed, "", "  ")
		if err == nil {
			return string(out)
		}
	}
	// Plain string: return as-is.
	return s.value
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

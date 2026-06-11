package secrets

// View renders the Secrets Manager reveal overlay. The layout matches the SQS
// poll modal pattern: a titled box with a phase-specific body.

import (
	"fmt"
	"strings"
)

// RevealView renders the reveal overlay for the given screen dimensions.
// It delegates to phase-specific sub-views.
func (c *Component) RevealView() string {
	s := &c.Reveal
	switch s.Phase {
	case PhaseConfirm:
		return c.confirmView()
	case PhaseFetch:
		return c.fetchingView()
	case PhaseDisplay:
		return c.displayView()
	}
	return ""
}

func (c *Component) confirmView() string {
	s := &c.Reveal
	var b strings.Builder
	b.WriteString("Reveal secret value?\n\n")
	b.WriteString(fmt.Sprintf("  Secret: %s\n\n", s.SecretID))
	b.WriteString("  The value will be displayed in the terminal.\n")
	b.WriteString("  It will NOT be written to disk or exported.\n\n")
	b.WriteString("  y  confirm    n/esc  cancel")
	return b.String()
}

func (c *Component) fetchingView() string {
	s := &c.Reveal
	return fmt.Sprintf("Fetching secret value for: %s\n\nPress esc to cancel.", s.SecretID)
}

func (c *Component) displayView() string {
	s := &c.Reveal
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Secret: %s", s.SecretID))
	if s.versionID != "" {
		b.WriteString(fmt.Sprintf("  (version: %s)", s.versionID))
	}
	b.WriteString("\n\n")
	b.WriteString(s.renderValue())
	b.WriteString("\n\n")
	if s.isString {
		b.WriteString("  r  reveal/mask    esc  close")
	} else {
		b.WriteString("  esc  close")
	}
	return b.String()
}

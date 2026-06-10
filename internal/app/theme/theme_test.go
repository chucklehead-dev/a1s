package theme

import "testing"

// TestValidANSI16Color exercises ValidANSI16Color directly (never via
// applyTheme, which mutates package state): Lip Gloss ANSI16 indexes pass
// through, and anything else is rejected to "".
func TestValidANSI16Color(t *testing.T) {
	for _, s := range []string{"0", "1", "8", "15"} {
		if got := ValidANSI16Color(s); got != s {
			t.Errorf("ValidANSI16Color(%q) = %q, want it accepted", s, got)
		}
	}
	for _, s := range []string{"", "01", " 1", "1 ", "-1", "16", "abc", "#001122", "purple"} {
		if got := ValidANSI16Color(s); got != "" {
			t.Errorf("ValidANSI16Color(%q) = %q, want rejected to \"\"", s, got)
		}
	}
}

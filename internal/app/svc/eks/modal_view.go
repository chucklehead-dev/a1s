package eks

import (
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// ModalView renders the EKS handoff modal for the active phase. Pure read of
// component state (rendered inside every frame while the overlay is open).
func (c *Component) ModalView() string {
	s := &c.Modal
	st := c.Session.Styles
	var lines []string
	switch s.Phase {
	case PhaseConfirm:
		lines = s.confirmLines(st)
	case PhasePreparing:
		lines = s.contextLines(st, "k9s handoff")
		lines = append(lines, "", "describing cluster + writing kubeconfig…", "", st.Dim.Render("esc cancel"))
	case PhaseFailed:
		lines = s.contextLines(st, "k9s handoff unavailable")
		lines = append(lines, "", st.Err.Render("⚠ "+s.failure), "", st.Dim.Render("esc close"))
	}
	if s.w > 0 {
		for i, line := range lines {
			lines[i] = theme.Truncate(line, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// contextLines is the shared header: cluster, scope, and role context shown
// in every phase (matching the sessions/ecs ModalScreen naming contract —
// the confirm names cluster AND role because k9s holds a live channel).
func (s *ModalScreen) contextLines(st theme.Styles, title string) []string {
	return []string{
		st.Accent.Render(title),
		st.Dim.Render("cluster: ") + s.Target.ClusterName,
		st.Dim.Render("scope: ") + s.Target.ScopeLabel,
		st.Dim.Render("role: ") + s.Target.RoleLabel,
	}
}

func (s *ModalScreen) confirmLines(st theme.Styles) []string {
	lines := s.contextLines(st, "Launch k9s")
	lines = append(lines,
		"",
		"Hand the terminal to "+K9sBinary+"?",
		st.Dim.Render("ephemeral kubeconfig · aws eks get-token credentials · k9s can mutate the cluster"),
		"",
		st.Dim.Render("y/enter launch · n/esc cancel"),
	)
	return lines
}

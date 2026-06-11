package sessions

import (
	"strconv"

	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// ModalView renders the session modal for the active phase. Pure read of
// component state (rendered inside every frame while the overlay is open).
func (c *Component) ModalView() string {
	s := &c.Modal
	st := c.Session.Styles
	var lines []string
	switch s.Phase {
	case PhasePick:
		lines = s.pickLines(st)
	case PhasePorts:
		lines = s.portsLines(st)
	case PhaseConfirm:
		lines = s.confirmLines(st)
	case PhaseStarting:
		lines = s.contextLines(st, "Starting "+s.Kind.Label()+" session")
		lines = append(lines, "", "waiting for ssm:StartSession…", "", st.Dim.Render("esc cancel"))
	case PhaseFailed:
		lines = s.contextLines(st, "Session unavailable")
		lines = append(lines, "", st.Err.Render("⚠ "+s.failure), "", st.Dim.Render("esc close"))
	}
	if s.note != "" {
		lines = append(lines, "", st.Dim.Render(s.note))
	}
	if s.w > 0 {
		for i, line := range lines {
			lines[i] = theme.Truncate(line, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// contextLines is the shared header: a styled title plus the instance, role,
// and scope context every phase shows (the confirm modal's naming contract).
func (s *ModalScreen) contextLines(st theme.Styles, title string) []string {
	lines := []string{
		st.Accent.Render(title),
		st.Dim.Render("instance: ") + s.Target.InstanceID,
		st.Dim.Render("role: ") + s.Target.RoleLabel,
		st.Dim.Render("scope: ") + s.Target.ScopeLabel,
	}
	return lines
}

func (s *ModalScreen) pickLines(st theme.Styles) []string {
	choice := func(idx int, label, desc string) string {
		if s.cursor == idx {
			return st.Accent.Render("> "+label) + "  " + st.Dim.Render(desc)
		}
		return "  " + label + "  " + st.Dim.Render(desc)
	}
	lines := s.contextLines(st, "SSM session")
	lines = append(lines,
		"",
		choice(0, "shell       ", "interactive shell (s)"),
		choice(1, "port forward", "forward a local port (p)"),
		"",
		s.agentLine(st),
		"",
		st.Dim.Render("s/p choose · ↑/↓ move · enter select · esc cancel"),
	)
	return lines
}

func (s *ModalScreen) portsLines(st theme.Styles) []string {
	lines := s.contextLines(st, "Port forward")
	lines = append(lines,
		"",
		st.Dim.Render("local port:  ")+s.Ports.InputView("local"),
		st.Dim.Render("remote port: ")+s.Ports.InputView("remote"),
		"",
		st.Dim.Render("tab switch · enter continue · esc back"),
	)
	return lines
}

func (s *ModalScreen) confirmLines(st theme.Styles) []string {
	lines := s.contextLines(st, "Start "+s.Kind.Label()+" session")
	if s.Kind == KindPortForward {
		if local, remote, err := s.portValues(); err == nil {
			lines = append(lines, st.Dim.Render("forward: ")+
				"localhost:"+strconv.Itoa(local)+" → "+s.Target.InstanceID+":"+strconv.Itoa(remote))
		}
	}
	lines = append(lines,
		st.Dim.Render("agent: ")+s.agentText(),
		"",
		"Hand the terminal to "+PluginBinary+"?",
		"",
		st.Dim.Render("y/enter start · n/esc cancel"),
	)
	return lines
}

// agentLine renders the live verification state for the picker.
func (s *ModalScreen) agentLine(st theme.Styles) string {
	return st.Dim.Render("agent: ") + s.agentText()
}

func (s *ModalScreen) agentText() string {
	if !s.verified {
		return "verifying…"
	}
	text := s.info.PingStatus
	if s.info.PlatformName != "" {
		text += " (" + s.info.PlatformName + ")"
	}
	return text
}

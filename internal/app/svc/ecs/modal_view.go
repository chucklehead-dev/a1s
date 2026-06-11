package ecs

import (
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// ModalView renders the ECS exec modal for the active phase. Pure read of
// component state (rendered inside every frame while the overlay is open).
func (c *Component) ModalView() string {
	s := &c.Modal
	st := c.Session.Styles
	var lines []string
	switch s.Phase {
	case PhaseResolving:
		lines = s.contextLines(st, "ECS exec")
		lines = append(lines, "", "resolving running tasks…", "", st.Dim.Render("esc cancel"))
	case PhasePickContainer:
		lines = s.pickerLines(c, st)
	case PhaseConfirm:
		lines = s.confirmLines(st)
	case PhaseStarting:
		lines = s.contextLines(st, "ECS exec")
		lines = append(lines, "", "waiting for ecs:ExecuteCommand…", "", st.Dim.Render("esc cancel"))
	case PhaseFailed:
		lines = s.contextLines(st, "ECS exec unavailable")
		lines = append(lines, "", st.Err.Render("⚠ "+s.failure), "", st.Dim.Render("esc close"))
	case PhaseNoTasks:
		lines = s.contextLines(st, "ECS exec unavailable")
		lines = append(lines, "", "no running tasks found for this service", "", st.Dim.Render("esc close"))
	case PhaseExecDisabled:
		lines = s.contextLines(st, "ECS exec unavailable")
		lines = append(lines,
			"",
			"execute-command is not enabled on any running task",
			st.Dim.Render("re-deploy the service with enableExecuteCommand: true"),
			"",
			st.Dim.Render("esc close"),
		)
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

// contextLines is the shared header: service and scope context shown in
// every phase (matching sessions.ModalScreen's naming contract).
func (s *ModalScreen) contextLines(st theme.Styles, title string) []string {
	return []string{
		st.Accent.Render(title),
		st.Dim.Render("service: ") + s.Target.ServiceName,
		st.Dim.Render("cluster: ") + s.Target.Cluster,
		st.Dim.Render("scope: ") + s.Target.ScopeLabel,
	}
}

func (s *ModalScreen) pickerLines(c *Component, st theme.Styles) []string {
	lines := s.contextLines(st, "ECS exec — select container")
	lines = append(lines, "")
	rows := c.pickerRows()
	for i, row := range rows {
		label := "  " + row.label
		if i == s.cursor {
			label = st.Accent.Render("> " + row.label)
		}
		lines = append(lines, label)
	}
	lines = append(lines, "", st.Dim.Render("↑/↓ move · enter select · esc cancel"))
	return lines
}

func (s *ModalScreen) confirmLines(st theme.Styles) []string {
	lines := s.contextLines(st, "Start interactive shell")
	if len(s.tasks) > 0 && s.selTask < len(s.tasks) {
		task := s.tasks[s.selTask]
		lines = append(lines, st.Dim.Render("task: ")+task.ShortID)
		if len(task.Containers) > 0 && s.selCont < len(task.Containers) {
			lines = append(lines, st.Dim.Render("container: ")+task.Containers[s.selCont].Name)
		}
	}
	lines = append(lines,
		"",
		"Hand the terminal to "+PluginBinary+"?",
		st.Dim.Render("command: "+ExecCommand),
		"",
		st.Dim.Render("y/enter exec · n/esc cancel"),
	)
	return lines
}

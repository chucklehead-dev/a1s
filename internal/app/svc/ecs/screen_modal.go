package ecs

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// Phase is the modal's interaction step.
type Phase int

const (
	// PhaseResolving waits on ListTasks+DescribeTasks.
	PhaseResolving Phase = iota
	// PhasePickContainer presents the task/container picker when multiple
	// containers are available. Skipped when there is exactly one container.
	PhasePickContainer
	// PhaseConfirm is the y/n confirmation showing cluster/service/task/container.
	PhaseConfirm
	// PhaseStarting waits on ExecuteCommand.
	PhaseStarting
	// PhaseFailed shows a resolve/exec failure until dismissed.
	PhaseFailed
	// PhaseNoTasks is the degrade when no running tasks are found.
	PhaseNoTasks
	// PhaseExecDisabled is the degrade when enableExecuteCommand is false.
	PhaseExecDisabled
)

// Target identifies the ECS service a session targets, plus the display and
// handoff context resolved app-side from the row's origin scope.
type Target struct {
	// Cluster is the ECS cluster name (from the service's ClusterArn or the
	// service's cluster field in the CloudFormation resource).
	Cluster string
	// ServiceName is the ECS service name or ARN.
	ServiceName string
	ScopeLabel  string // origin scope alias + region for display
	RoleLabel   string // credential identity
	Region      string
	Profile     string // source SDK profile name for the plugin handoff
}

// ModalScreen is the ECS exec modal: task/container resolver, optional
// container picker, confirmation, and the exec/handoff tail.
type ModalScreen struct {
	Phase Phase
	// Gen is the modal generation, the stale-guard discriminator.
	Gen    int
	Target Target

	tasks   []awsclient.ECSTaskInfo
	cursor  int // container picker cursor
	selTask int // selected task index
	selCont int // selected container index
	failure string
	note    string

	pluginPath string
	req        awsclient.ECSExecRequest

	handoffSessionID string
	handoffTarget    string // task ARN for exit notice

	w, h int
}

func NewModalScreen() ModalScreen {
	return ModalScreen{}
}

func (s *ModalScreen) SetSize(w, h int) {
	s.w, s.h = w, h
}

// TextEntryFocused always returns false (no text fields in this modal).
func (s *ModalScreen) TextEntryFocused() bool { return false }

// OpenModal opens the modal for the given target, starts task resolution
// immediately via the origin-scope client, and returns the async command.
func (c *Component) OpenModal(h Host, target Target, api awsclient.ECSExecAPI, pluginPath string) tea.Cmd {
	s := &c.Modal
	s.Gen++
	s.Phase = PhaseResolving
	s.Target = target
	s.tasks = nil
	s.cursor = 0
	s.selTask = 0
	s.selCont = 0
	s.failure = ""
	s.note = ""
	s.pluginPath = pluginPath
	s.req = awsclient.ECSExecRequest{}
	s.handoffSessionID = ""
	s.handoffTarget = ""
	c.Session.API = api
	h.SetStatus("")
	return tea.Batch(h.SetBusy(true), ResolveTasksCmd(api, s.Gen, target.Cluster, target.ServiceName))
}

// closeModal is the shared teardown: bump the generation so in-flight results
// drop, clear the spinner, and flip the app overlay closed.
func (c *Component) closeModal(h Host) {
	c.Modal.Gen++
	c.Modal.Phase = PhaseResolving
	h.SetBusy(false)
	h.CloseECSOverlay()
}

// UpdateModal routes one message to the modal.
func (c *Component) UpdateModal(h Host, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch c.Modal.Phase {
	case PhaseResolving, PhaseStarting:
		// Waiting for async — only allow cancel.
		if km.String() == "esc" {
			c.closeModal(h)
			h.SetStatus("ECS exec cancelled")
		}
		return nil
	case PhasePickContainer:
		return c.updatePicker(h, km)
	case PhaseConfirm:
		return c.updateConfirm(h, km)
	case PhaseFailed, PhaseNoTasks, PhaseExecDisabled:
		switch km.String() {
		case "esc", "enter", "n":
			c.closeModal(h)
		}
		return nil
	}
	return nil
}

func (c *Component) updatePicker(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	rows := c.pickerRows()
	switch km.String() {
	case "up", "k":
		if s.cursor > 0 {
			s.cursor--
		}
	case "down", "j":
		if s.cursor < len(rows)-1 {
			s.cursor++
		}
	case "enter":
		if s.cursor < len(rows) {
			r := rows[s.cursor]
			s.selTask = r.taskIdx
			s.selCont = r.contIdx
			s.Phase = PhaseConfirm
			s.note = ""
		}
	case "esc":
		c.closeModal(h)
		h.SetStatus("ECS exec cancelled")
	}
	return nil
}

func (c *Component) updateConfirm(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	switch km.String() {
	case "y", "enter":
		req, err := c.buildExecRequest()
		if err != nil {
			s.note = "⚠ " + err.Error()
			return nil
		}
		s.req = req
		s.note = ""
		s.Phase = PhaseStarting
		return tea.Batch(h.SetBusy(true), ExecCommandCmd(c.Session.API, s.Gen, req))
	case "n", "esc":
		c.closeModal(h)
		h.SetStatus("ECS exec cancelled")
	}
	return nil
}

// buildExecRequest shapes the ExecuteCommand request from the current selection.
func (c *Component) buildExecRequest() (awsclient.ECSExecRequest, error) {
	s := &c.Modal
	if s.selTask >= len(s.tasks) {
		return awsclient.ECSExecRequest{}, fmt.Errorf("task index out of range")
	}
	task := s.tasks[s.selTask]
	req := awsclient.ECSExecRequest{
		Cluster: s.Target.Cluster,
		TaskARN: task.TaskARN,
		Command: ExecCommand,
	}
	if len(task.Containers) > 0 && s.selCont < len(task.Containers) {
		req.Container = task.Containers[s.selCont].Name
	}
	return req, nil
}

// fail parks the modal on the failure screen.
func (s *ModalScreen) fail(reason string) {
	s.Phase = PhaseFailed
	s.failure = reason
}

// HandleTasksResolved lands the ListTasks+DescribeTasks result. Stale
// generations drop; zero tasks degrades to PhaseNoTasks; tasks without
// enableExecuteCommand degrade to PhaseExecDisabled.
func (c *Component) HandleTasksResolved(h Host, msg TasksResolvedMsg) tea.Cmd {
	s := &c.Modal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		s.fail("could not resolve tasks: " + msg.Err.Error())
		return nil
	}
	if len(msg.Tasks) == 0 {
		s.Phase = PhaseNoTasks
		return nil
	}
	// Filter to tasks with enableExecuteCommand set.
	var enabled []awsclient.ECSTaskInfo
	for _, t := range msg.Tasks {
		if t.EnableExecuteCommand {
			enabled = append(enabled, t)
		}
	}
	if len(enabled) == 0 {
		s.Phase = PhaseExecDisabled
		return nil
	}
	s.tasks = enabled
	s.cursor = 0
	s.selTask = 0
	s.selCont = 0
	// If there is exactly one task with one container, skip the picker.
	if len(enabled) == 1 && len(enabled[0].Containers) <= 1 {
		s.Phase = PhaseConfirm
	} else {
		s.Phase = PhasePickContainer
	}
	return nil
}

// HandleExecStarted lands the ExecuteCommand result. Stale generations drop;
// on success the modal closes and the terminal is handed to session-manager-plugin.
func (c *Component) HandleExecStarted(h Host, msg ExecStartedMsg) tea.Cmd {
	s := &c.Modal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		target := s.Target
		c.closeModal(h)
		h.ShowECSError("Could not start ECS exec session", target, msg.Err)
		return nil
	}
	args, err := PluginArgs(msg.Session, s.Target.Region, s.Target.Profile, s.req.TaskARN,
		awsclient.SSMEndpoint(s.Target.Region))
	if err != nil {
		s.fail("could not build the plugin handoff: " + err.Error())
		return nil
	}
	s.handoffSessionID = msg.Session.SessionID
	s.handoffTarget = s.req.TaskARN
	pluginPath := s.pluginPath
	c.closeModal(h)
	h.SetStatus("ECS exec session " + msg.Session.SessionID + " starting")
	return PluginHandoffCmd(pluginPath, msg.Session.SessionID, args)
}

// HandlePluginExited lands the plugin's exit after the terminal handoff,
// matched by the live handoff's session id.
func (c *Component) HandlePluginExited(h Host, msg PluginExitedMsg) tea.Cmd {
	s := &c.Modal
	if s.handoffSessionID == "" || msg.SessionID != s.handoffSessionID {
		return nil
	}
	taskTarget := s.handoffTarget
	s.handoffSessionID = ""
	s.handoffTarget = ""
	if msg.Err != nil {
		h.SetStatus("⚠ " + PluginBinary + " failed: " + msg.Err.Error())
		return nil
	}
	h.SetStatus("ECS exec session ended: " + ecsShortTaskARN(taskTarget))
	return nil
}

// ecsShortTaskARN returns the last path component of a task ARN for display.
func ecsShortTaskARN(arn string) string {
	if i := strings.LastIndex(arn, "/"); i >= 0 {
		return arn[i+1:]
	}
	return arn
}

// ecsShortID extracts the trailing 12-character task ID from a full task ARN,
// mirroring awsclient.ecsShortID for display in the container picker. The task
// ARN form is arn:aws:ecs:{region}:{account}:task/{cluster}/{taskid} (new) or
// arn:aws:ecs:{region}:{account}:task/{taskid} (old); we always trim to the
// last 12 characters of the last path component for a compact, unambiguous ID.
func ecsShortID(arn string) string {
	last := arn
	for i := len(arn) - 1; i >= 0; i-- {
		if arn[i] == '/' {
			last = arn[i+1:]
			break
		}
	}
	if len(last) > 12 {
		return last[len(last)-12:]
	}
	return last
}

// ModalHelpBindings reports the modal's live key help for the footer.
func (c *Component) ModalHelpBindings() []key.Binding {
	switch c.Modal.Phase {
	case PhasePickContainer:
		return []key.Binding{
			key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
			key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhaseConfirm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "exec")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")),
		}
	default:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	}
}

// pickerRow is one row in the container picker list.
type pickerRow struct {
	label   string
	taskIdx int
	contIdx int
}

func (c *Component) pickerRows() []pickerRow {
	s := &c.Modal
	var rows []pickerRow
	for ti, task := range s.tasks {
		for ci, cont := range task.Containers {
			label := fmt.Sprintf("%s / %s", task.ShortID, cont.Name)
			if cont.Status != "" && cont.Status != "RUNNING" {
				label += " (" + cont.Status + ")"
			}
			rows = append(rows, pickerRow{label: label, taskIdx: ti, contIdx: ci})
		}
		if len(task.Containers) == 0 {
			rows = append(rows, pickerRow{
				label:   task.ShortID,
				taskIdx: ti,
				contIdx: 0,
			})
		}
	}
	return rows
}

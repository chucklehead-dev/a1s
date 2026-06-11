package ecs

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds every single AWS call the ECS exec flow issues.
const CallTimeout = 30 * time.Second

// ResolveTasksCmd lists running tasks for the service and describes them to
// resolve containers + enableExecuteCommand state. Gen attributes the result
// to the live modal.
func ResolveTasksCmd(api awsclient.ECSExecAPI, gen int, cluster, service string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		arns, err := api.ListTasks(ctx, cluster, service)
		if err != nil {
			return TasksResolvedMsg{Gen: gen, Err: err}
		}
		if len(arns) == 0 {
			return TasksResolvedMsg{Gen: gen, Tasks: nil}
		}
		tasks, err := api.DescribeTasks(ctx, cluster, arns)
		return TasksResolvedMsg{Gen: gen, Tasks: tasks, Err: err}
	}
}

// ExecCommandCmd issues ecs:ExecuteCommand and returns the SSM session payload.
func ExecCommandCmd(api awsclient.ECSExecAPI, gen int, req awsclient.ECSExecRequest) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		sess, err := api.ExecuteCommand(ctx, req)
		return ExecStartedMsg{Gen: gen, Session: sess, Err: err}
	}
}

// PluginHandoffCmd suspends the TUI and hands the terminal to
// session-manager-plugin via tea.ExecProcess (the $EDITOR pattern),
// returning PluginExitedMsg when the session ends. The argv shape is
// identical to the SSM sessions handoff (PluginArgs reuses the sessions
// package's JSON envelope: same Session shape, same operation "StartSession",
// same six-element argv).
func PluginHandoffCmd(pluginPath, sessionID string, args []string) tea.Cmd {
	return tea.ExecProcess(exec.Command(pluginPath, args...), func(err error) tea.Msg { //nolint:gosec // pluginPath comes from exec.LookPath(PluginBinary); args are built by PluginArgs
		return PluginExitedMsg{SessionID: sessionID, Err: err}
	})
}

// PluginArgs builds session-manager-plugin's argv for an ECS ExecuteCommand
// session. The shape is identical to the SSM StartSession argv (six elements,
// same JSON envelopes) because the ECS Session type is the same as the SSM
// Session type on the wire, and the plugin consumes both identically:
//
//  1. the ExecuteCommand response JSON ({"SessionId","TokenValue","StreamUrl"})
//  2. the AWS region
//  3. the literal operation name "StartSession"
//  4. the source AWS profile name ("" for non-profile credentials)
//  5. the StartSession request parameters JSON ({"Target": taskARN})
//  6. the SSM/ECS endpoint URL
//
// The "Target" in argv[4] is the ECS task ARN (the ExecuteCommand target).
// The endpoint in argv[5] is the SSM endpoint — the plugin speaks the SSM
// data-channel protocol regardless of whether the session was started via SSM
// StartSession or ECS ExecuteCommand.
func PluginArgs(sess awsclient.SSMSession, region, profile, taskARN, endpoint string) ([]string, error) {
	type startSessionResponse struct {
		SessionID  string `json:"SessionId"`
		TokenValue string `json:"TokenValue"`
		StreamURL  string `json:"StreamUrl"`
	}
	type startSessionRequest struct {
		Target string `json:"Target"`
	}
	payload, err := json.Marshal(startSessionResponse{
		SessionID:  sess.SessionID,
		TokenValue: sess.TokenValue,
		StreamURL:  sess.StreamURL,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal ECS exec session payload: %w", err)
	}
	request, err := json.Marshal(startSessionRequest{Target: taskARN})
	if err != nil {
		return nil, fmt.Errorf("marshal ECS exec session request: %w", err)
	}
	return []string{string(payload), region, "StartSession", profile, string(request), endpoint}, nil
}

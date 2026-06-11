package ecs

// Async result messages for the ECS exec modal. TasksResolvedMsg and
// ExecStartedMsg carry the modal generation (bumped on every open/close);
// handlers drop mismatches — the stale-guard recipe in docs/ARCHITECTURE.md.
// PluginExitedMsg is matched by session id (the modal closes BEFORE the
// terminal handoff, exactly as the sessions cluster documents).

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// TasksResolvedMsg delivers the ListTasks+DescribeTasks result.
type TasksResolvedMsg struct {
	Gen   int
	Tasks []awsclient.ECSTaskInfo
	Err   error
}

// ExecStartedMsg delivers the ExecuteCommand session payload, or the failure.
type ExecStartedMsg struct {
	Gen     int
	Session awsclient.SSMSession
	Err     error
}

// PluginExitedMsg reports session-manager-plugin's exit after the
// tea.ExecProcess handoff. SessionID matches it to the live handoff.
type PluginExitedMsg struct {
	SessionID string
	Err       error
}

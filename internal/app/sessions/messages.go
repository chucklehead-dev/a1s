package sessions

// Async result messages for the session modal. VerifiedMsg and StartedMsg
// carry the modal generation (bumped on every open/close); handlers drop
// mismatches — the stale-guard recipe in docs/ARCHITECTURE.md. PluginExitedMsg
// is the documented exception: the modal closes BEFORE the terminal handoff
// (so its generation has already moved), and ExecProcess is exclusive — the
// exit is matched against the live handoff's session id instead, kin to the
// editor-close path matching by temp-file path.

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// VerifiedMsg delivers the DescribeInstanceInformation result for the
// modal's instance.
type VerifiedMsg struct {
	Gen  int
	Info awsclient.SSMInstanceInfo
	Err  error
}

// StartedMsg delivers the StartSession payload, or the start failure.
type StartedMsg struct {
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

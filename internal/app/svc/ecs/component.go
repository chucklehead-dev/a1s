// Package ecs is the ECS ExecuteCommand cluster. It implements the ECS exec
// extra from service-wave-design.md §4.6: a hotkey on AWS::ECS::Service rows
// that resolves a running task + container picker, verifies enableExecuteCommand,
// shows a confirm modal, issues ecs:ExecuteCommand, and hands the terminal to
// session-manager-plugin via tea.ExecProcess (the sessions handoff pattern).
//
// Architecture:
//   - Host is the tiny compile-asserted facade for app-effect writes.
//   - Session carries construction-stable deps (clients, keys, styles).
//   - Component embeds Session + ModalScreen; embedded once in *model.
//   - Async results carry Gen; mismatched results are dropped (stale guard).
//
// LIVE-TIER BOUNDARY: ExecuteCommand returns an SSM session payload identical
// in shape to SSM StartSession. session-manager-plugin consumes that payload
// over a websocket data channel; the app never speaks the channel protocol.
// Plugin handoff is live-tier-only (like SSM sessions); harness tests prove
// the call shape and argv contract, not the websocket.
//
// READ-ONLY GATE: ecs:ExecuteCommand opens an interactive shell into a live
// container — write-in-spirit even if it issues no CloudControl mutations.
// The action is read-only-gated exactly like ssm:StartSession.
package ecs

import (
	"os/exec"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type that triggers ECS exec.
// The action fires on service rows (and degrades gracefully if the service has
// no running tasks).
const TargetTypeName = "AWS::ECS::Service"

// PluginBinary reuses the session-manager-plugin binary (same as SSM sessions).
// ECS ExecuteCommand returns a Session object identical to SSM StartSession;
// the same plugin consumes it.
const PluginBinary = "session-manager-plugin"

// InstallHint is the status-line degrade when the plugin is missing.
const InstallHint = "⚠ session-manager-plugin not found on PATH — see https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html"

// ExecCommand is the shell to launch inside the container. Following the AWS
// CLI convention, we use "/bin/sh" for the default interactive shell.
const ExecCommand = "/bin/sh"

// Component bundles the cluster's state; embedded once in the root model.
type Component struct {
	Session Session
	Modal   ModalScreen
}

// Session carries the cluster's construction-stable dependencies. Clients are
// resolved app-side at open time from the row's origin scope and stored here.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles

	// API is set by the ServiceAction Factory before OpenModal is called.
	API awsclient.ECSExecAPI
	// Region and Profile are set at open time for the plugin handoff argv.
	Region  string
	Profile string
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value modal state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
		Modal:   NewModalScreen(),
	}
}

// LookPlugin reports the session-manager-plugin path, or ("", false) when it
// is not on PATH. The lookup is a var so tests can fake a present or absent
// plugin without touching PATH.
var LookPlugin = func() (string, bool) {
	path, err := exec.LookPath(PluginBinary)
	if err != nil {
		return "", false
	}
	return path, true
}

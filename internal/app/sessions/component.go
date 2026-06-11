// Package sessions is the SSM instance-session cluster: the `!` row action
// on AWS::EC2::Instance rows that starts an interactive shell or a
// port-forwarding session through SSM Session Manager and hands the terminal
// to the AWS session-manager-plugin via tea.ExecProcess (the $EDITOR
// pattern; see docs/ARCHITECTURE.md). Built to the carve conventions like
// internal/app/streams: a tiny Host facade for app-effect writes, exported
// Component methods for shell reads, and async results stale-guarded inside
// the package on the modal's own generation.
package sessions

import (
	"os/exec"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// TargetTypeName is the only resource type carrying instance sessions.
const TargetTypeName = "AWS::EC2::Instance"

// PluginBinary is the AWS Session Manager plugin executable the terminal is
// handed to. It owns the websocket data channel; a1s never speaks it.
const PluginBinary = "session-manager-plugin"

// PortForwardingDocument is the SSM session document for port forwards.
const PortForwardingDocument = "AWS-StartPortForwardingSession"

// InstallHint is the status-line degrade when the plugin is missing.
const InstallHint = "⚠ session-manager-plugin not found on PATH — see https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Modal   ModalScreen
}

// Session carries the cluster's construction-stable dependencies.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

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

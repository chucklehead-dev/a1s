// Package sfn is the Step Functions cluster: executions-as-stream-source
// (ListExecutions entries into the event-stream pane) and the start-execution
// flow ($EDITOR input JSON + StartExecution). Follows the carve conventions:
// a tiny Host facade for app-effect writes, exported Component methods for
// shell reads, and async results stale-guarded on the execution table's own
// generation.
package sfn

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type this cluster handles.
const TargetTypeName = "AWS::StepFunctions::StateMachine"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
}

// Session carries the cluster's construction-stable dependencies. The client
// is resolved app-side at open time and set here for the lifetime of one
// execution session.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles

	// Client is set by the ServiceAction Factory before any cluster method is called.
	Client awsclient.SFNClient
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
	}
}

// ApplyStyles propagates updated Styles into the session (called by the root
// model's applyStyles funnel whenever the palette changes).
func (c *Component) ApplyStyles(s theme.Styles) {
	c.Session.Styles = s
}

// Package invoke is the Lambda invocation cluster: the `i` row action on
// AWS::Lambda::Function rows that opens a JSON payload editor, shows a
// confirmation modal (with invocation type toggle), calls lambda:Invoke, and
// renders the result (status, payload, log tail). Built to the carve
// conventions like internal/app/sessions and internal/app/streams: a tiny Host
// facade for app-effect writes, exported Component methods for shell reads, and
// async results stale-guarded inside the package on the modal's own generation.
//
// Unlike mutate's write flows (CloudControl CRUD), invocations are synchronous
// by design: lambda:Invoke waits for execution to complete (RequestResponse) or
// enqueues the event and returns 202 immediately (Event). There is no polling or
// WatchEventsMsg handoff.
package invoke

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// TargetTypeName is the only resource type carrying the invoke action.
const TargetTypeName = "AWS::Lambda::Function"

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

// New constructs a Component with zero-value modal state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
		Modal:   NewModalScreen(),
	}
}

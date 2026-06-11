// Package sns is the SNS publish cluster: the `p` row action on
// AWS::SNS::Topic rows that opens a form (optional Subject, optional
// MessageGroupId for FIFO topics), hands the terminal to $EDITOR for the
// message body, shows a confirmation modal (topic ARN, byte size, subscriber
// count), calls sns:Publish, and displays the resulting MessageId.
//
// Architecture:
//   - Host is the tiny compile-asserted facade for app-effect writes.
//   - Session carries construction-stable deps (resolved clients, keys, styles).
//   - Component embeds Session + PublishScreen and is embedded once in *model.
//   - Async results carry Gen; mismatched results are dropped (stale guard).
//
// FIFO topics (ARN ending in ".fifo"): the form requires MessageGroupId;
// MessageDeduplicationId is optional. The ARN suffix is detected at open time
// and documented in the form.
package sns

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type that triggers the SNS publish action.
const TargetTypeName = "AWS::SNS::Topic"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Publish PublishScreen
}

// Session carries the cluster's construction-stable dependencies. Clients are
// resolved app-side at open time from the row's origin scope and stored here
// for the lifetime of one publish session.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles

	// Clients are set by the ServiceAction Factory before OpenPublish is called.
	Publisher   awsclient.SNSPublisher
	Attributer  awsclient.SNSTopicAttributer
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value publish state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
		Publish: NewPublishScreen(),
	}
}

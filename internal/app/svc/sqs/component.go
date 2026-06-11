// Package sqs is the SQS bounded-polling cluster. It implements the SQS
// surface from service-wave-design.md §4.3: a poll form modal, a results
// table, peek/consume semantics (with the DLQ-redrive risk documented), a
// produce flow (SendMessage via $EDITOR), and an optional DLQ redrive.
//
// Architecture:
//   - Host is the tiny compile-asserted facade for app-effect writes.
//   - Session carries construction-stable deps (resolved clients, keys,
//     styles). The cluster never holds *model or *awsSession directly.
//   - Component embeds Session + PollScreen and is embedded once in *model.
//   - Async results carry Gen; mismatched results are dropped (stale guard).
//
// KEY SIDE-EFFECT DOCUMENTED: SQS has no side-effect-free peek. ReceiveMessage
// ALWAYS starts a visibility timeout on the returned messages, hiding them from
// other consumers until the timeout elapses. The receiveCount for each message
// INCREMENTS on every receive — peeking a message N times increments its
// receiveCount by N. When receiveCount exceeds the queue's maxReceiveCount, the
// message is moved to the DLQ (dead-letter queue) automatically. This is a
// non-recoverable side effect and is documented prominently in the surface UI.
package sqs

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type that triggers the SQS poll action.
const TargetTypeName = "AWS::SQS::Queue"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Poll    PollScreen
}

// Session carries the cluster's construction-stable dependencies. Clients are
// resolved app-side at open time from the row's origin scope and stored here
// for the lifetime of one poll session.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles

	// Clients are set by the ServiceAction Factory before OpenPoll is called.
	Poller   awsclient.SQSPoller
	Consumer awsclient.SQSConsumer
	Sender   awsclient.SQSSender
	Redriver awsclient.SQSRedriver
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value poll state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
		Poll:    NewPollScreen(),
	}
}

package sns

// Async result messages for the SNS publish surface.
//
// All result messages carry Gen so handlers can drop results that arrive
// after the publish was closed or superseded (the standard stale-guard recipe
// from docs/ARCHITECTURE.md — same pattern as invoke.InvokeResultMsg).
//
// EditorClosedMsg uses path-match staleness (the documented exception): the
// overlay may close before the $EDITOR ExecProcess is issued, so a
// generation-based guard would not work.

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// AttrsFetchedMsg delivers the topic attributes fetch result (used to populate
// the confirm step's subscriber count).
type AttrsFetchedMsg struct {
	Gen   int
	Attrs awsclient.SNSTopicAttributes
	Err   error
}

// PublishResultMsg delivers the sns:Publish outcome.
type PublishResultMsg struct {
	Gen       int
	MessageID string
	Err       error
}

// EditorClosedMsg is delivered when the $EDITOR launched for message body
// editing exits (tea.ExecProcess). Matched against the live session's path
// to drop a stale close.
type EditorClosedMsg struct {
	Path string
	Err  error
}

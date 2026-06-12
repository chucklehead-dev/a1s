package main

// Service-action registry tests (slice 0 keystone): the dispatch routes the
// right action for a row's type, no action for other types, ReadOnly gating
// suppresses the surface in read-only mode, unhandled keys fall through to the
// screens, and the help-section provider groups the registry into the help
// screen's sections. The PORTED actions' own behaviour stays covered by the
// unchanged session/invoke/copy/streams/metrics suites; these tests assert the
// seam itself.

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"

	"github.com/chucklehead-dev/a1s/internal/app/invoke"
	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeLambdaInvoker satisfies awsclient.LambdaInvoker so opening the invoke
// modal never builds an AWS client (the pure-state tests discard the editor
// command anyway).
type fakeLambdaInvoker struct{}

func (fakeLambdaInvoker) InvokeFunction(_ context.Context, _ awsclient.InvokeRequest) (awsclient.InvokeResult, error) {
	return awsclient.InvokeResult{}, nil
}

// withType returns a browsing-with-rows model whose active type is typeName,
// the single gate every Applies predicate keys on.
func withType(t *testing.T, typeName string) model {
	t.Helper()
	m := browsingWithRows(t)
	m.aws.typeName = typeName
	return m
}

// TestServiceActionRightActionForType: the session action's Applies matches the
// EC2 type and no other registered action claims the '!' key, so dispatch routes
// '!' to the session factory on an EC2 row.
func TestServiceActionRightActionForType(t *testing.T) {
	withFakePlugin(t, true)
	m := withType(t, sessions.TargetTypeName)
	m.providers.ssm = func(*awsSession) ssmSessionAPI { return fakeSSMAPI{} }

	cmd, handled := m.dispatchServiceAction(hotkey('!'))
	if !handled {
		t.Fatalf("'!' on an EC2 row not handled by the registry")
	}
	if cmd == nil {
		t.Fatalf("session factory returned a nil command; want the open command")
	}
	if m.overlay != overlaySession {
		t.Fatalf("overlay = %v, want overlaySession", m.overlay)
	}
}

// TestServiceActionNoActionForOtherType: '!' on a type whose Applies is false
// (an S3 bucket) is not handled, so the key falls through to the screens.
func TestServiceActionNoActionForOtherType(t *testing.T) {
	m := withType(t, "AWS::S3::Bucket")

	_, handled := m.dispatchServiceAction(hotkey('!'))
	if handled {
		t.Fatalf("'!' on a non-EC2 row was handled; want fall-through")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none (no session on a bucket)", m.overlay)
	}
}

// TestServiceActionReadOnlyGated: a ReadOnly action (SSM session) is suppressed
// in read-only mode — the surface stays closed and the read-only status is set.
// The key is consumed (the gate ran), matching the pre-port switch.
func TestServiceActionReadOnlyGated(t *testing.T) {
	withFakePlugin(t, true)
	m := withType(t, sessions.TargetTypeName)
	m.providers.ssm = func(*awsSession) ssmSessionAPI { return fakeSSMAPI{} }
	m.readOnly = true

	_, handled := m.dispatchServiceAction(hotkey('!'))
	if !handled {
		t.Fatalf("'!' in read-only mode not handled; the gate must consume it")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v in read-only mode, want none (surface suppressed)", m.overlay)
	}
	if !strings.Contains(m.status, "read-only") {
		t.Fatalf("status = %q, want the read-only notice", m.status)
	}
}

// TestServiceActionReadActionNotGated: a read action (copy-identifier) runs in
// read-only mode — read-only suppresses only the ReadOnly entries.
func TestServiceActionReadActionNotGated(t *testing.T) {
	m := browsingWithRows(t)
	m.readOnly = true

	_, handled := m.dispatchServiceAction(hotkey('Y'))
	if !handled {
		t.Fatalf("'Y' (copy) not handled in read-only mode; reads must not be gated")
	}
	if !strings.Contains(m.status, "copied") {
		t.Fatalf("status = %q, want the copied confirmation", m.status)
	}
}

// TestServiceActionFallThroughUnhandledKey: a key with no registered action for
// the current type (an unbound char) is not handled, so the dispatch returns
// false and the screens get the key.
func TestServiceActionFallThroughUnhandledKey(t *testing.T) {
	m := withType(t, "AWS::S3::Bucket")

	if _, handled := m.dispatchServiceAction(hotkey('z')); handled {
		t.Fatalf("unbound key 'z' was handled by the registry; want fall-through")
	}
}

// TestServiceActionFallThroughOffTypeGateButOnKey: logs ('l') on a non-log
// type is not handled (Applies false), so the key falls through to the list's
// column-pan meaning — the overload the registry must preserve.
func TestServiceActionLogsFallThroughOffLogCapableType(t *testing.T) {
	// EC2::Instance is not log-capable (only Logs::LogGroup and Lambda are).
	m := withType(t, sessions.TargetTypeName)

	if _, handled := m.dispatchServiceAction(hotkey('l')); handled {
		t.Fatalf("'l' on a non-log-capable type was handled; want fall-through to column-pan")
	}
}

// TestServiceActionInvokeRoutesOnLambda: the Lambda-gated invoke action claims
// 'i' on a Lambda row and is not handled elsewhere.
func TestServiceActionInvokeRoutesOnLambda(t *testing.T) {
	m := withType(t, invoke.TargetTypeName)
	m.providers.lambda = func(*awsSession) lambdaInvokerAPI { return fakeLambdaInvoker{} }

	cmd, handled := m.dispatchServiceAction(hotkey('i'))
	if !handled {
		t.Fatalf("'i' on a Lambda row not handled by the registry")
	}
	if cmd == nil {
		t.Fatalf("invoke factory returned nil; want the editor-open command")
	}
	if m.overlay != overlayInvoke {
		t.Fatalf("overlay = %v, want overlayInvoke", m.overlay)
	}

	// 'i' on a non-Lambda type falls through.
	other := withType(t, "AWS::S3::Bucket")
	if _, handled := other.dispatchServiceAction(hotkey('i')); handled {
		t.Fatalf("'i' on a non-Lambda row was handled; want fall-through")
	}
}

// TestServiceHelpSectionsGroupByRegistry: the provider groups the registry into
// the help screen's sections (EC2 and Lambda each one row, the CloudWatch
// section carrying the row-action rows), in first-appearance order. The empty
// HelpNote-less / Section-less entries (metrics, copy) contribute no section.
func TestServiceHelpSectionsGroupByRegistry(t *testing.T) {
	sections := serviceHelpSections(appkeysDefault())

	want := []struct {
		title string
		rows  int
	}{
		{"CloudWatch & CloudTrail", 2}, // logs, history (follow/:changes are spliced in by helpServiceSections, not here)
		{"EC2", 1},                     // session
		{"Lambda", 1},                  // invoke
		{"S3", 1},                      // bucket drill (enter on bucket row)
		{"Kinesis", 1},                 // shard table (enter on stream row)
		{"DynamoDB", 1},                // table viewer (enter on table row)
		{"SQS", 1},                     // poll
		{"Step Functions", 1},          // executions stream source (enter on state machine row)
		{"Secrets Manager", 1},         // reveal secret value (confirm-gated)
		{"SNS", 1},                     // publish
		{"ECS", 1},                     // exec (ECS exec extra)
		{"CloudFormation", 1},          // stack-events stream source (enter on stack row)
		{"EKS", 1},                     // kubeconfig + k9s handoff (enter on cluster row)
	}
	if len(sections) != len(want) {
		t.Fatalf("sections = %d, want %d: %+v", len(sections), len(want), sections)
	}
	for i, w := range want {
		if sections[i].title != w.title {
			t.Fatalf("section[%d].title = %q, want %q", i, sections[i].title, w.title)
		}
		if len(sections[i].rows) != w.rows {
			t.Fatalf("section[%d] (%s) rows = %d, want %d", i, w.title, len(sections[i].rows), w.rows)
		}
	}

	// The EC2 and Lambda rows carry the shipped constraint notes.
	if note := sections[1].rows[0].note; note != "SSM-managed instances only" {
		t.Fatalf("EC2 note = %q, want the SSM constraint", note)
	}
	if note := sections[2].rows[0].note; note != "Lambda function rows only" {
		t.Fatalf("Lambda note = %q, want the Lambda constraint", note)
	}
	if note := sections[6].rows[0].note; note != "SQS queue rows only" {
		t.Fatalf("SQS note = %q, want the SQS constraint", note)
	}
	if note := sections[7].rows[0].note; note != "state machine rows only" {
		t.Fatalf("Step Functions note = %q, want the state machine constraint", note)
	}
	if note := sections[9].rows[0].note; note != "publish to topic (SNS topic rows)" {
		t.Fatalf("SNS note = %q, want the SNS constraint", note)
	}
	if note := sections[10].rows[0].note; note != "ECS service rows only" {
		t.Fatalf("ECS note = %q, want the ECS constraint", note)
	}
	if note := sections[11].rows[0].note; note != "stack rows: event history" {
		t.Fatalf("CloudFormation note = %q, want the stack-events constraint", note)
	}
	if note := sections[12].rows[0].note; note != "EKS cluster rows only" {
		t.Fatalf("EKS note = %q, want the EKS constraint", note)
	}
}

// TestHelpServiceSectionsSpliceHelpOnlyRows: helpServiceSections (the help
// screen's consumer) splices the help-only rows into the CloudWatch section,
// so it reads logs, follow, history, :changes, :alarms, metrics.
func TestHelpServiceSectionsSpliceHelpOnlyRows(t *testing.T) {
	sections := helpServiceSections(appkeysDefault())
	if sections[0].title != "CloudWatch & CloudTrail" {
		t.Fatalf("section[0].title = %q, want CloudWatch & CloudTrail", sections[0].title)
	}
	rows := sections[0].rows
	if len(rows) != 6 {
		t.Fatalf("CloudWatch rows = %d, want 6 (logs, follow, history, :changes, :alarms, metrics)", len(rows))
	}
	if rows[1].desc != "follow" {
		t.Fatalf("row[1].desc = %q, want follow (spliced after logs)", rows[1].desc)
	}
	if rows[3].key != ":changes" {
		t.Fatalf("row[3].key = %q, want :changes (spliced after history)", rows[3].key)
	}
	if rows[4].key != ":alarms" {
		t.Fatalf("row[4].key = %q, want :alarms (spliced beside :changes)", rows[4].key)
	}
	if rows[5].desc != "metrics" {
		t.Fatalf("row[5].desc = %q, want metrics (spliced after :alarms)", rows[5].desc)
	}
}

// TestServiceActionRebindFlowsThrough: a config rebind of the session action's
// key is honored by dispatch, because the action resolves its binding from the
// live key map via KeyFor (not a frozen constant).
func TestServiceActionRebindFlowsThrough(t *testing.T) {
	withFakePlugin(t, true)
	m := withType(t, sessions.TargetTypeName)
	m.providers.ssm = func(*awsSession) ssmSessionAPI { return fakeSSMAPI{} }
	// Rebind the session action from '!' to '@'.
	m.browse.Session.Keys.Session = key.NewBinding(key.WithKeys("@"), key.WithHelp("@", "ssm session"))

	if _, handled := m.dispatchServiceAction(hotkey('!')); handled {
		t.Fatalf("'!' still handled after rebinding session to '@'")
	}
	if _, handled := m.dispatchServiceAction(hotkey('@')); !handled {
		t.Fatalf("'@' not handled after rebinding session to it")
	}
	if m.overlay != overlaySession {
		t.Fatalf("overlay = %v after rebound key, want overlaySession", m.overlay)
	}
}

// appkeysDefault is the default key map, the help provider's input.
func appkeysDefault() keyMap { return appkeys.Default() }

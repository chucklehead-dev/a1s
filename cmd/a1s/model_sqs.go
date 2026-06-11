package main

// SQS poll entry point: the list-row 'p' hotkey on AWS::SQS::Queue rows.
// The SQS clients resolve through the row's origin scope; the poll form,
// results table, produce flow, and redrive confirm live in internal/app/svc/sqs.

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
)

// sqsPollAvailable reports whether the selected list row can open the SQS poll
// modal: browsing AWS::SQS::Queue with a row selected.
func (m *model) sqsPollAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != sqs.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openSQSPoll opens the SQS poll form for the selected queue row. The clients
// resolve through the row's origin scope; the modal state machine takes it
// from there.
func (m *model) openSQSPoll() tea.Cmd {
	if !m.sqsPollAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if m.aws == nil {
		return nil
	}

	// SQS queue URL is the CloudControl identifier for AWS::SQS::Queue.
	queueURL := ref.Identifier
	queueARN := sqsARNFromURL(queueURL)
	isFIFO := strings.HasSuffix(queueURL, ".fifo")

	poller, err := m.sqsPollerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SQS poll", err,
			m.resourceErrorFields("sqs:ReceiveMessage", sqs.TargetTypeName, ref.Scope)...)
		return nil
	}
	consumer, err := m.sqsConsumerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SQS poll", err,
			m.resourceErrorFields("sqs:DeleteMessage", sqs.TargetTypeName, ref.Scope)...)
		return nil
	}
	sender, err := m.sqsSenderForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SQS poll", err,
			m.resourceErrorFields("sqs:SendMessage", sqs.TargetTypeName, ref.Scope)...)
		return nil
	}
	redriver, err := m.sqsRedriverForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SQS poll", err,
			m.resourceErrorFields("sqs:StartMessageMoveTask", sqs.TargetTypeName, ref.Scope)...)
		return nil
	}

	// Bind clients into the component session for this poll lifetime.
	m.sqsPoll.Session.Poller = poller
	m.sqsPoll.Session.Consumer = consumer
	m.sqsPoll.Session.Sender = sender
	m.sqsPoll.Session.Redriver = redriver

	open := m.sqsPoll.OpenPoll(m, queueURL, queueARN, isFIFO)
	m.setOverlay(overlaySQSPoll)
	return open
}

// sqsARNFromURL infers the QueueARN from the URL when the detail isn't loaded.
// SQS queue URLs follow the pattern:
//
//	https://sqs.<region>.amazonaws.com/<account-id>/<queue-name>
//
// so the ARN is:  arn:aws:sqs:<region>:<account-id>:<queue-name>
//
// When parsing fails, returns "" (disables redrive until URL is parseable).
func sqsARNFromURL(queueURL string) string {
	if queueURL == "" {
		return ""
	}
	rest := strings.TrimPrefix(queueURL, "https://")
	slashIdx := strings.Index(rest, "/")
	if slashIdx < 0 {
		return ""
	}
	host := rest[:slashIdx]
	path := rest[slashIdx+1:] // "<account-id>/<queue-name>"

	// Extract region from host: sqs.<region>.amazonaws.com
	hostParts := strings.SplitN(host, ".", 2)
	if len(hostParts) < 2 {
		return ""
	}
	domain := hostParts[1] // "<region>.amazonaws.com"
	dotIdx := strings.Index(domain, ".")
	if dotIdx < 0 {
		return ""
	}
	region := domain[:dotIdx]

	parts := strings.SplitN(path, "/", 2)
	if len(parts) != 2 {
		return ""
	}
	accountID, queueName := parts[0], parts[1]
	return "arn:aws:sqs:" + region + ":" + accountID + ":" + queueName
}

// sqsPollHelpBindings returns the SQS poll hotkey for the help header, present
// only while browsing SQS queues.
func (m *model) sqsPollHelpBindings() []key.Binding {
	if m.aws == nil || m.aws.typeName != sqs.TargetTypeName {
		return nil
	}
	return []key.Binding{m.browse.Session.Keys.Poll}
}

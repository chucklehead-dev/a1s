package main

// SNS publish entry point: the 'p' hotkey on AWS::SNS::Topic rows.
// The SNS clients resolve through the row's origin scope; the publish form,
// editor, confirm, and result display live in internal/app/svc/sns.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svcsns "github.com/chucklehead-dev/a1s/internal/app/svc/sns"
)

// snsPublishAvailable reports whether the selected list row can open the SNS
// publish modal: browsing AWS::SNS::Topic with a row selected.
func (m *model) snsPublishAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svcsns.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openSNSPublish opens the SNS publish surface for the selected topic row.
// The clients resolve through the row's origin scope.
func (m *model) openSNSPublish() tea.Cmd {
	if !m.snsPublishAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if m.aws == nil {
		return nil
	}

	// SNS topic ARN is the CloudControl identifier for AWS::SNS::Topic.
	topicARN := ref.Identifier

	publisher, err := m.snsPublisherForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SNS publish", err,
			m.resourceErrorFields("sns:Publish", svcsns.TargetTypeName, ref.Scope)...)
		return nil
	}
	attributer, err := m.snsTopicAttributerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SNS publish", err,
			m.resourceErrorFields("sns:GetTopicAttributes", svcsns.TargetTypeName, ref.Scope)...)
		return nil
	}

	// Bind clients into the component session for this publish lifetime.
	m.snsPublish.Session.Publisher = publisher
	m.snsPublish.Session.Attributer = attributer

	open := m.snsPublish.OpenPublish(m, topicARN)
	m.setOverlay(overlaySNSPublish)
	return open
}

// snsPublishHelpBindings returns the SNS publish hotkey for the help header,
// present only while browsing SNS topics.
func (m *model) snsPublishHelpBindings() []key.Binding {
	if m.aws == nil || m.aws.typeName != svcsns.TargetTypeName {
		return nil
	}
	return []key.Binding{m.browse.Session.Keys.Poll}
}

// dispatchSNSPublish is the Factory for the SNS serviceAction entry.
func (m *model) dispatchSNSPublish() (tea.Cmd, bool) {
	if !m.snsPublishAvailable() {
		return nil, false
	}
	if m.readOnlyGate() {
		return nil, true
	}
	return m.openSNSPublish(), true
}

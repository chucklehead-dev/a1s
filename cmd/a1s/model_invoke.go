package main

// Lambda invoke entry point: the list-row `i` hotkey on
// AWS::Lambda::Function rows. The Lambda client resolves through the row's
// origin scope (group rows invoke through their member region, never the
// group); the editor round-trip, confirm modal, invoke call, and result
// display live in internal/app/invoke.

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/invoke"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// invokeAvailable reports whether the selected list row can open the Lambda
// invoke modal: browsing AWS::Lambda::Function with a row selected.
func (m *model) invokeAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != invoke.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openInvokeModal opens the Lambda invoke payload editor for the selected
// function. The client resolves through the row's origin scope; the editor
// is opened immediately and the modal state machine takes it from there.
func (m *model) openInvokeModal() tea.Cmd {
	if !m.invokeAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	invoker, err := m.lambdaInvokerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open Lambda invoke", err, m.resourceErrorFields("lambda:Invoke", m.aws.typeName, ref.Scope)...)
		return nil
	}
	origin := m.originForScope(ref.Scope)
	scopeLabel := strings.TrimSpace(origin.Context + " " + origin.Region)
	open := m.lambdaInvoke.OpenModal(m, ref.Identifier, scopeLabel, invoker)
	m.setOverlay(overlayInvoke)
	return open
}

// openLogStreamFromInvoke jumps to the CloudWatch logs for a Lambda function
// directly from the invoke result view. The function must be the one currently
// in the result view (the invoke overlay is open).
//
// This mirrors openLogStream but resolves the log group from the function name
// in the modal (not from the current list selection, which may have moved).
func (m *model) openLogStreamFromInvoke(functionName string) tea.Cmd {
	if m.aws == nil {
		return nil
	}
	group, ok := streams.LogGroupForType(invoke.TargetTypeName, functionName)
	if !ok {
		return nil
	}
	// Resolve the lister from the browse scope (the invoke overlay is still
	// open at this point; the scope has not changed).
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	lister, err := m.logEventsListerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open logs", err, m.resourceErrorFields("FilterLogEvents", invoke.TargetTypeName, ref.Scope)...)
		return nil
	}
	tailer, _ := m.liveTailStarterForScope(ref.Scope)
	src := streams.LogsSource{
		Lister:   lister,
		Tailer:   tailer,
		Group:    group,
		PageSize: m.browse.Session.FetchCfg.PageSize * 25,
	}
	// Close the invoke overlay and open the logs pane.
	m.closeOverlay()
	return m.openEventStream(streams.KindLogs, src, group)
}

// invokeHelpBindings returns the invoke hotkey for the help header, present
// only while browsing Lambda functions.
func (m *model) invokeHelpBindings() []key.Binding {
	if m.aws == nil || m.aws.typeName != invoke.TargetTypeName {
		return nil
	}
	return []key.Binding{m.browse.Session.Keys.Invoke}
}

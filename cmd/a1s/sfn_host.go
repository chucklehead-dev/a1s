package main

import (
	tea "charm.land/bubbletea/v2"

	svcsfn "github.com/chucklehead-dev/a1s/internal/app/svc/sfn"
)

// Compile-time assertion that *model implements svcsfn.Host.
var _ svcsfn.Host = (*model)(nil)

// SetStatus and SetBusy are already on *model (satisfying the Host interface via
// the shared shell_status.go implementation).

// ShowSFNError routes a terminal SFN operation failure to the app's full-width
// error modal (which wraps long messages). Use for failures where the full
// formatted error must be readable.
func (m *model) ShowSFNError(title, detail string) {
	m.showErrorModal(title, &sfnStringError{title: title, detail: detail})
}

// sfnStringError adapts a bare string pair to the error interface for
// showErrorModal (which expects an error value for %v formatting).
type sfnStringError struct {
	title  string
	detail string
}

func (e *sfnStringError) Error() string {
	if e.detail != "" {
		return e.detail
	}
	return e.title
}

// openSFNExecutions is the Factory for the SFN executions-as-stream-source action.
// It resolves the state machine ARN from the selected row identifier, builds an
// SFNSource, and opens the event-stream pane on it.
func (m *model) openSFNExecutions() (tea.Cmd, bool) {
	if !m.sfnAvailable() {
		return nil, false
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return nil, false
	}
	m.sfn.Session.Client = m.aws.sfnAdapter()
	return m.openSFNExecutionStream(ref.Identifier), true
}

// sfnAvailable reports whether the current row is a Step Functions state
// machine row with an identifier available for the executions action.
func (m *model) sfnAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svcsfn.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

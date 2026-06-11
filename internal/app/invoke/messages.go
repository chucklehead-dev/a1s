package invoke

// Async result messages for the invoke modal.
//
// InvokeResultMsg carries the modal generation so handlers drop results that
// arrived after the modal was closed or superseded (the standard stale-guard
// recipe from docs/ARCHITECTURE.md).
//
// EditorClosedMsg matches the invoke flow's temp file by path, exactly like
// mutate's create/edit path-match exception — the modal closes before the
// ExecProcess is issued, so a generation-based guard cannot work.

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// InvokeResultMsg delivers the outcome of one lambda invocation.
type InvokeResultMsg struct {
	Gen    int
	Result awsclient.InvokeResult
	Err    error
}

// EditorClosedMsg is delivered when the $EDITOR launched for payload editing
// exits (tea.ExecProcess). Path is the temp file that was edited; Err is any
// launch or run failure. The handler reads Path, validates the JSON, and
// either reopens (invalid JSON annotated in-file) or advances to the confirm
// step. Matched against the live modal's path to drop a stale close.
type EditorClosedMsg struct {
	Path string
	Err  error
}

// LogsFromInvokeMsg is fired when the operator presses 'l' from the result
// view. The app-layer handler intercepts this to call openLogStream for the
// Lambda function's CloudWatch log group. The invoke overlay is closed
// implicitly when the logs pane opens.
type LogsFromInvokeMsg struct {
	FunctionName string
}

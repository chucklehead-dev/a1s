package invoke

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds the lambda:Invoke AWS call.
const CallTimeout = 30 * time.Second

// EditorCmd suspends the TUI and opens path in $EDITOR via tea.ExecProcess,
// returning EditorClosedMsg when the editor exits. Mirrors mutate.EditorCmd
// exactly; both packages own one end of the editor round-trip through their
// local message types (documented path-match staleness exception).
func EditorCmd(path string) tea.Cmd {
	return tea.ExecProcess(editbuf.Command(path), func(err error) tea.Msg {
		return EditorClosedMsg{Path: path, Err: err}
	})
}

// InvokeCmd issues lambda:Invoke through the origin-scope invoker. Gen
// attributes the result to the live modal; stale results (mismatched gen) are
// dropped by the message handler.
func InvokeCmd(invoker awsclient.LambdaInvoker, gen int, req awsclient.InvokeRequest) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		result, err := invoker.InvokeFunction(ctx, req)
		return InvokeResultMsg{Gen: gen, Result: result, Err: err}
	}
}

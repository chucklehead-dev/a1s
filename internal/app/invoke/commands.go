package invoke

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds the lambda:Invoke AWS call.
const CallTimeout = 30 * time.Second

// editorClosedMsg wraps one editor exit in the package's typed message; it
// is the wrap func handed to the shared editbuf.Flow so the root model's
// type switch keeps routing this cluster's closes independently (documented
// path-match staleness exception).
func editorClosedMsg(path string, err error) tea.Msg {
	return EditorClosedMsg{Path: path, Err: err}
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

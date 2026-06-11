package dynamodb

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
)

// EditorClosedMsg is delivered when the $EDITOR launched for an item
// edit/create exits (via tea.ExecProcess). Path is the temp file edited;
// Err is any launch/run failure. Matched against the live write session's
// TempPath to drop stale closes.
type EditorClosedMsg struct {
	Path string
	Err  error
}

// EditorCmd opens $EDITOR on the named file via tea.ExecProcess and delivers
// an EditorClosedMsg when the editor exits. Mirrors invoke.EditorCmd.
func EditorCmd(path string) tea.Cmd {
	return tea.ExecProcess(editbuf.Command(path), func(err error) tea.Msg {
		return EditorClosedMsg{Path: path, Err: err}
	})
}

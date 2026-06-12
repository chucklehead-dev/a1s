package dynamodb

import (
	tea "charm.land/bubbletea/v2"
)

// EditorClosedMsg is delivered when the $EDITOR launched for an item
// edit/create exits (via tea.ExecProcess). Path is the temp file edited;
// Err is any launch/run failure. Matched against the live editor flow's
// path to drop stale closes.
type EditorClosedMsg struct {
	Path string
	Err  error
}

// editorClosedMsg wraps one editor exit in the package's typed message; it
// is the wrap func handed to the shared editbuf.Flow so the root model's
// type switch keeps routing this cluster's closes independently.
func editorClosedMsg(path string, err error) tea.Msg {
	return EditorClosedMsg{Path: path, Err: err}
}

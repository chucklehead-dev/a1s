// Package filepicker is a thin wrapper over charm.land/bubbles/v2/filepicker
// that presents a unified Model supporting two interaction modes:
//
//   - ModeFile (pick an existing file, e.g. for upload)
//   - ModeDir  (pick a directory, e.g. for multi-object save)
//
// The component owns its own state, Update, View, and SetSize; it reports a
// typed Result to the caller — Selected(path) or Cancelled — following the
// component intent pattern documented in docs/components/filepicker.md.
// It has no app effects and starts no AWS work.
package filepicker

import (
	"os"
	"path/filepath"

	bubblespicker "charm.land/bubbles/v2/filepicker"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// Mode controls what the filepicker allows the operator to select.
type Mode int

const (
	// ModeFile lets the operator navigate directories and select a regular
	// file. Directories are traversable but not selectable.
	ModeFile Mode = iota
	// ModeDir lets the operator navigate directories and select a directory.
	// Files are visible for orientation but not selectable.
	ModeDir
)

// Result is the outcome reported to the caller via Model.Result after Update
// processes a message that concludes the interaction.
type Result struct {
	// Path is the absolute path selected by the operator. Empty when the
	// interaction was cancelled or is still in progress.
	Path string
	// Cancelled is true when the operator pressed the cancel key (esc / back
	// from the root directory). A cancelled result never carries a Path.
	Cancelled bool
	// Done is true when the interaction is complete (either Path is set or
	// Cancelled is true). Callers should check Done before inspecting the
	// other fields.
	Done bool
}

// Model is the filepicker component state.
type Model struct {
	inner  bubblespicker.Model
	mode   Mode
	result Result
	width  int
	height int
}

// New creates a filepicker starting at startDir in the given mode. If
// startDir is empty, the user's home directory is used; if that cannot be
// determined, the working directory is used.
func New(startDir string, mode Mode) Model {
	if startDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			startDir = home
		} else {
			startDir = "."
		}
	}

	fp := bubblespicker.New()
	fp.CurrentDirectory = startDir
	fp.ShowHidden = false
	fp.AutoHeight = false

	switch mode {
	case ModeFile:
		fp.FileAllowed = true
		fp.DirAllowed = false
	case ModeDir:
		fp.FileAllowed = false
		fp.DirAllowed = true
	}

	return Model{
		inner: fp,
		mode:  mode,
	}
}

// Init returns the command needed to read the starting directory. Call this
// when the component first becomes visible (typically from the parent
// component's Init or from the message handler that opens the picker).
func (m *Model) Init() tea.Cmd {
	return m.inner.Init()
}

// SetSize propagates the allocated width and height into the inner picker.
// Call whenever the parent model receives a tea.WindowSizeMsg or resizes the
// overlay.
func (m *Model) SetSize(w, h int) {
	m.width = w
	m.height = h
	m.inner.SetHeight(h)
}

// Update processes one message. When the message concludes the interaction
// (selection or cancel), Model.Result().Done is true after Update returns.
// The returned tea.Cmd should be returned from the caller's own Update.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	// Cancel: esc from the root directory. The bubbles picker maps esc/h/back
	// to "go up one directory"; when we are already at the filesystem root
	// pressing back does nothing. We detect esc at the wrapper level and
	// treat it as cancel when the inner picker did not navigate up.
	if kp, ok := msg.(tea.KeyPressMsg); ok {
		if key.Matches(kp, m.inner.KeyMap.Back) {
			parent := filepath.Dir(m.inner.CurrentDirectory)
			if parent == m.inner.CurrentDirectory {
				// Already at root — esc means cancel.
				m.result = Result{Cancelled: true, Done: true}
				return nil
			}
		}
	}

	var cmd tea.Cmd
	m.inner, cmd = m.inner.Update(msg)

	// Detect selection: the inner picker sets m.inner.Path on enter when a
	// selectable entry is under the cursor. DidSelectFile checks both the key
	// press AND that m.Path is non-empty (set during Update), so it must be
	// called on the UPDATED model, not the pre-update copy.
	if ok, path := m.inner.DidSelectFile(msg); ok {
		m.result = Result{Path: path, Done: true}
	}

	return cmd
}

// Result returns the current interaction result. Done is false while the
// interaction is in progress. Callers should check Done after every Update.
func (m *Model) Result() Result {
	return m.result
}

// CurrentDirectory returns the directory currently displayed.
func (m *Model) CurrentDirectory() string {
	return m.inner.CurrentDirectory
}

// HighlightedPath returns the path of the currently highlighted entry, which
// may be a file or directory. Useful for showing a live path hint in the
// parent view.
func (m *Model) HighlightedPath() string {
	return m.inner.HighlightedPath()
}

// View renders the file picker. It does not include any surrounding chrome
// (title bar, border, help hints) — that is the caller's responsibility.
func (m *Model) View() string {
	return m.inner.View()
}

// Mode returns the interaction mode this picker was created with.
func (m *Model) Mode() Mode {
	return m.mode
}

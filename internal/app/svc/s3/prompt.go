package s3

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// PromptKind identifies what a WritePrompt is gathering.
type PromptKind int

const (
	// PromptNone means no write prompt is open.
	PromptNone PromptKind = iota
	// PromptNewObjectKey asks for the key of a new ($EDITOR-authored) object.
	PromptNewObjectKey
	// PromptUploadKey asks for the destination key of an uploaded local file.
	PromptUploadKey
	// PromptExportPath asks for the destination path+filename of a single
	// exported object (the typed filename wins over the object's own name).
	PromptExportPath
	// PromptDeleteConfirm is a yes/no confirmation before a batch delete.
	PromptDeleteConfirm
)

// WritePrompt is the cluster's small text-entry / confirm overlay for the write
// flows. It owns only the prompt input + label; the app owns the editor /
// filepicker round-trips that precede it and the AWS command that follows. This
// keeps the surface state in the cluster (like the browser filter) while the
// app effects stay app-side.
type WritePrompt struct {
	Kind  PromptKind
	Label string

	// payload carries the bytes/path the prompt is naming: editor body for a new
	// object, local path for an upload, object key for an export.
	payload []byte
	srcPath string
	objKey  string

	input  tuiprompt.Model
	styles theme.Styles

	width int
}

// PromptIntent is what a key press resolved the prompt to.
type PromptIntent int

const (
	// IntentNone: the key was consumed but the prompt stays open.
	IntentNone PromptIntent = iota
	// IntentSubmit: the operator committed the entered value / confirmed yes.
	IntentSubmit
	// IntentCancel: the operator cancelled (esc / n).
	IntentCancel
)

// Active reports whether a write prompt is open.
func (p *WritePrompt) Active() bool { return p.Kind != PromptNone }

// TextEntryFocused reports whether the prompt's input is capturing keystrokes
// (the confirm prompt is a y/n modal with no text entry).
func (p *WritePrompt) TextEntryFocused() bool {
	return p.Kind != PromptNone && p.Kind != PromptDeleteConfirm && p.input.Focused()
}

// Value is the current entered text (trimmed).
func (p *WritePrompt) Value() string { return normalizeKey(p.input.Value()) }

// openKeyPrompt opens a key/path text prompt prefilled with suggestion.
func (p *WritePrompt) openKeyPrompt(kind PromptKind, label, suggestion string) tea.Cmd {
	p.Kind = kind
	p.Label = label
	p.input = tuiprompt.New()
	p.input.SetValue(suggestion)
	p.input.SetWidth(maxInt(10, p.width-len(label)-4))
	return p.input.Focus()
}

// openConfirm opens a y/n delete confirmation.
func (p *WritePrompt) openConfirm(label string) {
	p.Kind = PromptDeleteConfirm
	p.Label = label
}

// updatePrompt processes a key for an open prompt and returns the resolved
// intent. Text prompts submit on enter and cancel on esc; the confirm prompt
// resolves on y / n.
func (p *WritePrompt) updatePrompt(msg tea.KeyPressMsg) PromptIntent {
	if p.Kind == PromptDeleteConfirm {
		switch msg.String() {
		case "y", "Y":
			return IntentSubmit
		case "n", "N", "esc":
			return IntentCancel
		}
		return IntentNone
	}
	ev, _ := p.input.Update(msg)
	switch ev.Kind {
	case tuiprompt.EventSubmit:
		return IntentSubmit
	case tuiprompt.EventCancel:
		return IntentCancel
	}
	return IntentNone
}

// SetSize stores the width for the input.
func (p *WritePrompt) SetSize(w, _ int) {
	p.width = w
	p.input.SetWidth(maxInt(10, w-len(p.Label)-4))
}

// View renders the prompt line (or the confirm question).
func (p *WritePrompt) View() string {
	switch p.Kind {
	case PromptDeleteConfirm:
		return p.styles.Crumb.Render(p.Label) + "  " + p.styles.Dim.Render("(y/n)")
	case PromptNone:
		return ""
	default:
		return p.styles.Crumb.Render(p.Label+" ") + p.input.View()
	}
}

// reset clears the prompt to closed.
func (p *WritePrompt) reset() {
	p.Kind = PromptNone
	p.Label = ""
	p.payload = nil
	p.srcPath = ""
	p.objKey = ""
	p.input.Blur()
}

// normalizeKey trims the value.
func normalizeKey(v string) string { return strings.TrimSpace(v) }

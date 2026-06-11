package mutate

// TagEditorScreen is the bulk tag editor's modal form (stage one): an
// operation selector (set value | remove), a tag key input, and a value
// input hidden for remove. enter validates and hands off to the shared
// confirmation overlay (BeginTagConfirmation); esc cancels the whole flow.
// Rendered as a centered modal like the save/export form.

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

const (
	tagEditorKeyField   = "key"
	tagEditorValueField = "value"
)

// tagEditorFocus tracks which form row owns the keyboard: the two text
// inputs (backed by internal/tui/form) or the operation selector.
type tagEditorFocus int

const (
	tagFocusKey tagEditorFocus = iota
	tagFocusValue
	tagFocusOp
)

// TagEditorScreen owns the form's local interaction state. Targets are the
// rows resolved when the editor opened (marked rows, else the selected row).
type TagEditorScreen struct {
	form    form.Model
	focus   tagEditorFocus
	Remove  bool
	Targets []DeleteTarget
	w, h    int
}

func NewTagEditorScreen() TagEditorScreen {
	return TagEditorScreen{form: form.New([]form.FieldSpec{
		{Name: tagEditorKeyField, Placeholder: "tag-key"},
		{Name: tagEditorValueField, Placeholder: "tag-value"},
	})}
}

// Open resets the form over targets and focuses the key field.
func (s *TagEditorScreen) Open(targets []DeleteTarget) tea.Cmd {
	s.Targets = append(s.Targets[:0], targets...)
	s.Remove = false
	s.focus = tagFocusKey
	s.form.SetValue(tagEditorKeyField, "")
	s.form.SetValue(tagEditorValueField, "")
	return s.form.Focus(tagEditorKeyField)
}

func (s *TagEditorScreen) SetSize(w, h int) {
	s.w, s.h = w, h
	inputW := w - 4
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

// TextEntryFocused reports whether a text input captures typing (the
// registry's text-entry gate; false on the operation selector row).
func (s *TagEditorScreen) TextEntryFocused() bool { return s.form.AnyFocused() }

// Spec is the tag edit the form currently describes.
func (s *TagEditorScreen) Spec() TagSpec {
	return TagSpec{
		Remove: s.Remove,
		Key:    strings.TrimSpace(s.form.Value(tagEditorKeyField)),
		Value:  s.form.Value(tagEditorValueField),
	}
}

// UpdateTagEditor drives the form. It lives on Component because enter hands
// off to the batch confirmation.
func (c *Component) UpdateTagEditor(h Host, msg tea.Msg) tea.Cmd {
	s := &c.TagEditor
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return s.form.Update(msg)
	}
	switch km.String() {
	case "tab":
		return s.cycleFocus(1)
	case "shift+tab":
		return s.cycleFocus(-1)
	case "enter":
		spec := s.Spec()
		if spec.Key == "" {
			h.SetStatus("⚠ tag key is required")
			s.focus = tagFocusKey
			return s.form.Focus(tagEditorKeyField)
		}
		return c.BeginTagConfirmation(h, spec, s.Targets)
	case "esc":
		s.form.Blur()
		h.CloseOverlay()
		h.SetStatus("tag edit cancelled")
		return nil
	}
	if s.focus == tagFocusOp {
		switch km.String() {
		case "left", "right", "h", "l", " ", "space":
			s.Remove = !s.Remove
		}
		return nil
	}
	return s.form.Update(msg)
}

// cycleFocus moves between the key input, the value input (skipped for
// remove), and the operation selector.
func (s *TagEditorScreen) cycleFocus(delta int) tea.Cmd {
	order := []tagEditorFocus{tagFocusKey, tagFocusValue, tagFocusOp}
	if s.Remove {
		order = []tagEditorFocus{tagFocusKey, tagFocusOp}
	}
	at := 0
	for i, f := range order {
		if f == s.focus {
			at = i
			break
		}
	}
	next := order[(at+delta+len(order))%len(order)]
	s.focus = next
	switch next {
	case tagFocusKey:
		return s.form.Focus(tagEditorKeyField)
	case tagFocusValue:
		return s.form.Focus(tagEditorValueField)
	default:
		s.form.Blur()
		return nil
	}
}

func (s *TagEditorScreen) View(h Host) string {
	st := h.Session().Styles
	setLabel, removeLabel := "set value", "remove"
	if s.Remove {
		removeLabel = st.Accent.Render("● " + removeLabel)
		setLabel = st.Dim.Render("○ " + setLabel)
	} else {
		setLabel = st.Accent.Render("● " + setLabel)
		removeLabel = st.Dim.Render("○ " + removeLabel)
	}
	opMarker := "  "
	if s.focus == tagFocusOp {
		opMarker = st.Accent.Render("› ")
	}
	lines := []string{
		st.Accent.Render("Edit Tags"),
		st.Dim.Render("applies to " + Pluralize(len(s.Targets), "resource")),
		"",
		st.Dim.Render("Operation"),
		opMarker + setLabel + "   " + removeLabel,
		"",
		st.Dim.Render("Tag key"),
		s.form.InputView(tagEditorKeyField),
	}
	if !s.Remove {
		lines = append(lines,
			"",
			st.Dim.Render("Value"),
			s.form.InputView(tagEditorValueField),
		)
	}
	footer := "enter confirm | tab field | esc cancel"
	if s.focus == tagFocusOp {
		footer = "enter confirm | tab field | space/←/→ toggle | esc cancel"
	}
	lines = append(lines, "", st.Dim.Render(footer))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *TagEditorScreen) HelpBindings(h Host) []key.Binding {
	return []key.Binding{h.Session().Keys.Select, keys.FieldSwitch, h.Session().Keys.Back}
}

package mutate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// ConfirmKind selects which mutation a ConfirmScreen confirms.
type ConfirmKind int

const (
	ConfirmDelete ConfirmKind = iota
	ConfirmCreate
	ConfirmUpdate
	ConfirmTags
)

// ConfirmScreen is the shared y/n confirmation overlay for the write operations:
// deleting the selected resource, submitting a validated create, and submitting a
// validated update (edit). It is display-only — the payload (delete target; the
// validated create desired-state; the update's current/desired/patch) lives on the
// model — so update() dispatches by kind to the model's submit methods, mirroring
// other controllers' mutate-then-Cmd pattern.
type ConfirmScreen struct {
	Kind       ConfirmKind
	TypeName   string
	Identifier string // delete/update target; empty for create
	DeleteRows []DeleteTarget
	Tag        TagSpec // the tag batch's edit (ConfirmTags; rows in DeleteRows)
	Summary    string  // create: YAML of the populated properties to be created
	// update fields:
	Current   string // current-state YAML (diff "before")
	Desired   string // desired-state YAML (diff "after")
	Patch     string // the RFC-6902 patch document to be submitted
	Immutable bool   // type is IMMUTABLE: editing deletes & recreates the resource
	w, h      int
}

func (s *ConfirmScreen) OpenDeleteBatch(typeName string, targets []DeleteTarget) {
	s.Kind = ConfirmDelete
	s.TypeName = typeName
	s.Identifier = ""
	if len(targets) == 1 {
		s.Identifier = targets[0].Ref.Identifier
	}
	s.DeleteRows = append(s.DeleteRows[:0], targets...)
	s.Summary = ""
}

// OpenTagBatch arms the tag-batch confirmation (the bulk tag editor's stage
// two): the spec plus the affected rows, listed like a marked delete.
func (s *ConfirmScreen) OpenTagBatch(typeName string, spec TagSpec, targets []DeleteTarget) {
	s.Kind = ConfirmTags
	s.TypeName = typeName
	s.Identifier = ""
	if len(targets) == 1 {
		s.Identifier = targets[0].Ref.Identifier
	}
	s.DeleteRows = append(s.DeleteRows[:0], targets...)
	s.Tag = spec
	s.Summary = ""
}

func (s *ConfirmScreen) OpenCreate(typeName, summary string) {
	s.Kind = ConfirmCreate
	s.TypeName = typeName
	s.Identifier = ""
	s.Summary = summary
}

func (s *ConfirmScreen) OpenUpdate(typeName, identifier, current, desired, patch string, immutable bool) {
	s.Kind = ConfirmUpdate
	s.TypeName = typeName
	s.Identifier = identifier
	s.Summary = ""
	s.Current = current
	s.Desired = desired
	s.Patch = patch
	s.Immutable = immutable
}

func (s *ConfirmScreen) SetSize(w, h int) { s.w, s.h = w, h }

func (s *ConfirmScreen) View(h Host) string {
	st := h.Session().Styles
	switch s.Kind {
	case ConfirmDelete:
		lines := []string{
			st.Err.Render("⚠ Delete " + s.TypeName),
			"",
		}
		lines = append(lines, s.deleteTargetLines(st)...)
		lines = append(lines,
			"This permanently deletes the resource and cannot be undone.",
			"",
			st.Dim.Render("y/enter confirm · n/esc cancel"),
		)
		if s.w > 0 {
			for i, line := range lines {
				lines[i] = theme.Truncate(line, s.w)
			}
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	case ConfirmTags:
		lines := []string{
			st.Err.Render("⚠ Tag update — " + s.Tag.Describe()),
			"",
		}
		lines = append(lines, s.deleteTargetLines(st)...)
		lines = append(lines,
			"This modifies the Tags property of "+Pluralize(len(s.DeleteRows), "resource")+" via UpdateResource.",
			"",
			st.Dim.Render("y/enter confirm · n/esc cancel"),
		)
		if s.w > 0 {
			for i, line := range lines {
				lines[i] = theme.Truncate(line, s.w)
			}
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	case ConfirmUpdate:
		return s.updateView(h)
	default: // ConfirmCreate
		lines := []string{st.Accent.Render("Create " + s.TypeName), ""}
		lines = append(lines, s.summaryLines(st)...)
		lines = append(lines,
			"",
			"Submit this resource for creation?",
			"",
			st.Dim.Render("y/enter submit · e edit again · n/esc cancel"),
		)
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
}

func (s *ConfirmScreen) deleteTargetLines(st theme.Styles) []string {
	if len(s.DeleteRows) == 0 {
		id := s.Identifier
		if s.w > 0 {
			id = theme.Truncate(id, s.w)
		}
		return []string{
			st.Dim.Render("identifier:"),
			st.Accent.Render(id),
			"",
		}
	}
	if len(s.DeleteRows) == 1 {
		target := s.DeleteRows[0]
		lines := []string{
			st.Dim.Render("identifier:"),
			st.Accent.Render(target.Ref.Identifier),
		}
		if target.ContextAlias != "" || target.Region != "" {
			lines = append(lines, st.Dim.Render("scope: ")+strings.TrimSpace(target.ContextAlias+" "+target.Region))
		}
		return append(lines, "")
	}
	maxTargets := s.h - 6
	if maxTargets < 1 {
		maxTargets = 1
	}
	lines := []string{st.Dim.Render(fmt.Sprintf("%d marked resources:", len(s.DeleteRows)))}
	lines = append(lines, fmt.Sprintf("%-18s  %-12s  %s", "Scope", "Region", "Identifier"))
	shown := len(s.DeleteRows)
	if shown > maxTargets {
		shown = maxTargets
	}
	for i := 0; i < shown; i++ {
		target := s.DeleteRows[i]
		lines = append(lines, fmt.Sprintf("%-18s  %-12s  %s", target.ContextAlias, target.Region, target.Ref.Identifier))
	}
	if shown < len(s.DeleteRows) {
		lines = append(lines, st.Dim.Render(fmt.Sprintf("… %d more target(s)", len(s.DeleteRows)-shown)))
	}
	return append(lines, "")
}

// updateView renders the edit confirmation: a header, an IMMUTABLE warning when
// the type is replaced on change, the current/desired states side-by-side, and the
// proposed JSON patch. The diff and patch blocks are height-budgeted (with "… N
// more" truncation) so a large resource can't overflow the frame, mirroring
// summaryLines.
func (s *ConfirmScreen) updateView(h Host) string {
	st := h.Session().Styles
	lines := []string{st.Accent.Render("Update " + s.TypeName)}
	if s.Identifier != "" {
		lines = append(lines, st.Dim.Render("identifier: ")+s.Identifier)
	}
	if s.Immutable {
		lines = append(lines, st.Err.Render("⚠ IMMUTABLE type: applying changes DELETES and RECREATES the resource."))
	}
	lines = append(lines, "")

	// Budget the remaining body height between the side-by-side diff and the patch.
	// Fixed chrome above is len(lines); below: blank + "JSON Patch:" + blank +
	// prompt = 4, plus the diff's own label line.
	avail := s.h - len(lines) - 4 - 1
	if avail < 2 {
		avail = 2
	}
	diffBudget := avail * 2 / 3
	if diffBudget < 1 {
		diffBudget = 1
	}
	patchBudget := avail - diffBudget
	if patchBudget < 1 {
		patchBudget = 1
	}

	lines = append(lines, s.diffLines(st, diffBudget)...)
	lines = append(lines,
		"",
		st.Dim.Render("JSON Patch:"),
	)
	lines = append(lines, clampBlock(st, prettyPatch(s.Patch), patchBudget, s.w)...)
	lines = append(lines,
		"",
		st.Dim.Render("y/enter submit · e edit again · n/esc cancel"),
	)
	// Clamp every line to the frame width so none can WRAP in the terminal — a
	// wrapped line would add an uncounted on-screen row and push the footer
	// off-frame. The diff rows already fit (two width-split columns); this guards
	// the fixed header/identifier/warning/prompt strings at narrow widths.
	if s.w > 0 {
		for i, ln := range lines {
			lines[i] = theme.Truncate(ln, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// diffLines renders the current → desired change as a git-style unified diff: a
// label, then deletions ("-", red), insertions ("+", green), and unchanged context
// (" ", dim), each truncated to the frame width. The body is capped to maxRows with
// a trailing "… N more" notice so it honours the caller's height budget. Returns
// the label line plus up to maxRows body lines.
func (s *ConfirmScreen) diffLines(st theme.Styles, maxRows int) []string {
	if maxRows < 1 {
		maxRows = 1
	}
	out := []string{st.Dim.Render("changes (- current, + desired):")}
	dl := props.UnifiedDiff(s.Current, s.Desired)
	if len(dl) == 0 {
		return append(out, st.Dim.Render("(no textual difference)"))
	}
	shown, overflow := len(dl), false
	if shown > maxRows {
		shown = maxRows - 1 // reserve the last row for the "… more" notice
		if shown < 0 {
			shown = 0
		}
		overflow = true
	}
	for i := 0; i < shown; i++ {
		out = append(out, styleDiffLine(st, dl[i], s.w))
	}
	if overflow {
		out = append(out, st.Dim.Render(fmt.Sprintf("… %d more diff line(s)", len(dl)-shown)))
	}
	return out
}

// styleDiffLine renders one unified-diff line: a ±/space marker, the text
// truncated to width as PLAIN text, then the op's color applied (so styling is
// never truncated mid-escape). Deletions are red, insertions green, context dim.
func styleDiffLine(st theme.Styles, d props.DiffLine, width int) string {
	marker, style := " ", st.Dim
	switch d.Op {
	case props.DiffDelete:
		marker, style = "-", st.DiffDel
	case props.DiffInsert:
		marker, style = "+", st.DiffAdd
	}
	text := marker + " " + d.Text
	if width > 0 {
		text = theme.Truncate(text, width)
	}
	return style.Render(text)
}

// clampBlock splits text into lines, truncates each to width, and returns AT MOST
// maxRows lines total: when the content overflows it keeps maxRows-1 lines and a
// trailing "… N more line(s)" notice, so the result never exceeds the caller's
// height budget (the off-by-one that would push the confirm view off-frame).
func clampBlock(st theme.Styles, text string, maxRows, width int) []string {
	if maxRows < 1 {
		maxRows = 1
	}
	trunc := func(line string) string {
		if width > 0 {
			return theme.Truncate(line, width)
		}
		return line
	}
	raw := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(raw) <= maxRows {
		out := make([]string, len(raw))
		for i, line := range raw {
			out[i] = trunc(line)
		}
		return out
	}
	keep := maxRows - 1 // reserve the last row for the "… more" notice
	out := make([]string, 0, maxRows)
	for i := 0; i < keep; i++ {
		out = append(out, trunc(raw[i]))
	}
	out = append(out, st.Dim.Render(fmt.Sprintf("… %d more line(s)", len(raw)-keep)))
	return out
}

// prettyPatch indents the compact patch JSON for display; on any parse failure it
// returns the patch unchanged (the stored patch submitted to AWS is always the
// compact original).
func prettyPatch(patch string) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(patch), "", "  "); err != nil {
		return patch
	}
	return buf.String()
}

// summaryLines renders the create summary — the YAML of the populated properties
// (no comments/descriptions) — clamped to width and capped to the available body
// height so a large object can't overflow the frame.
func (s *ConfirmScreen) summaryLines(st theme.Styles) []string {
	if strings.TrimSpace(s.Summary) == "" {
		return []string{st.Dim.Render("(no properties set)")}
	}
	raw := strings.Split(strings.TrimRight(s.Summary, "\n"), "\n")
	// Fixed chrome around the summary: title+blank above, blank+prompt+blank+hint
	// below = 6 lines.
	maxLines := s.h - 6
	if maxLines < 1 {
		maxLines = 1
	}
	out := make([]string, 0, len(raw))
	for i, line := range raw {
		if i >= maxLines {
			out = append(out, st.Dim.Render(fmt.Sprintf("… %d more line(s)", len(raw)-i)))
			break
		}
		if s.w > 0 {
			line = theme.Truncate(line, s.w)
		}
		out = append(out, line)
	}
	return out
}

// helpBindings advertises the overlay's live verbs (help-only bindings — the
// actual handling is the literal-key switch in update). help is unioned in by
// helpKeyMap (rendered in shellFooter).
func (s *ConfirmScreen) HelpBindings(h Host) []key.Binding {
	confirmVerb := "confirm"
	if s.Kind == ConfirmCreate || s.Kind == ConfirmUpdate {
		confirmVerb = "submit"
	}
	out := []key.Binding{
		key.NewBinding(key.WithKeys("y"), key.WithHelp("y", confirmVerb)),
	}
	if s.Kind == ConfirmCreate || s.Kind == ConfirmUpdate {
		out = append(out, key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit again")))
	}
	out = append(out, key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")))
	return out
}

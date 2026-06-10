package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/props"
)

// confirmKind selects which mutation a confirmScreen confirms.
type confirmKind int

const (
	confirmDelete confirmKind = iota
	confirmCreate
	confirmUpdate
)

// confirmScreen is the shared y/n confirmation overlay for the write operations:
// deleting the selected resource, submitting a validated create, and submitting a
// validated update (edit). It is display-only — the payload (delete target; the
// validated create desired-state; the update's current/desired/patch) lives on the
// model — so update() dispatches by kind to the model's submit methods, mirroring
// other controllers' mutate-then-Cmd pattern.
type confirmScreen struct {
	kind       confirmKind
	typeName   string
	identifier string // delete/update target; empty for create
	deleteRows []deleteTarget
	summary    string // create: YAML of the populated properties to be created
	// update fields:
	current   string // current-state YAML (diff "before")
	desired   string // desired-state YAML (diff "after")
	patch     string // the RFC-6902 patch document to be submitted
	immutable bool   // type is IMMUTABLE: editing deletes & recreates the resource
	w, h      int
}

func (s *confirmScreen) openDeleteBatch(typeName string, targets []deleteTarget) {
	s.kind = confirmDelete
	s.typeName = typeName
	s.identifier = ""
	if len(targets) == 1 {
		s.identifier = targets[0].Ref.identifier
	}
	s.deleteRows = append(s.deleteRows[:0], targets...)
	s.summary = ""
}

func (s *confirmScreen) openCreate(typeName, summary string) {
	s.kind = confirmCreate
	s.typeName = typeName
	s.identifier = ""
	s.summary = summary
}

func (s *confirmScreen) openUpdate(typeName, identifier, current, desired, patch string, immutable bool) {
	s.kind = confirmUpdate
	s.typeName = typeName
	s.identifier = identifier
	s.summary = ""
	s.current = current
	s.desired = desired
	s.patch = patch
	s.immutable = immutable
}

func (s *confirmScreen) setSize(w, h int) { s.w, s.h = w, h }

func (s *confirmScreen) update(m *model, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "y", "enter":
		switch s.kind {
		case confirmDelete:
			// Every delete confirm — single-row or marked — is armed by
			// beginDeleteConfirmation, so the batch state is always populated
			// here (submitDeleteBatch no-ops defensively if it is not).
			return m.submitDeleteBatch()
		case confirmUpdate:
			return m.submitUpdate()
		default:
			return m.submitCreate()
		}
	case "e":
		switch s.kind {
		case confirmCreate:
			return m.editAgain()
		case confirmUpdate:
			return m.editAgainUpdate()
		}
		return nil
	case "n", "esc":
		switch s.kind {
		case confirmCreate:
			m.cancelCreate("create cancelled")
			return nil
		case confirmUpdate:
			m.cancelEdit("edit cancelled")
			return nil
		case confirmDelete:
			m.cancelDeleteConfirmation()
			return nil
		}
		return m.goBack()
	}
	return nil
}

func (s *confirmScreen) view(m *model) string {
	switch s.kind {
	case confirmDelete:
		lines := []string{
			errStyle.Render("⚠ Delete " + s.typeName),
			"",
		}
		lines = append(lines, s.deleteTargetLines()...)
		lines = append(lines,
			"This permanently deletes the resource and cannot be undone.",
			"",
			dimStyle.Render("y/enter confirm · n/esc cancel"),
		)
		if s.w > 0 {
			for i, line := range lines {
				lines[i] = ansiTruncate(line, s.w)
			}
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	case confirmUpdate:
		return s.updateView()
	default: // confirmCreate
		lines := []string{accentStyle.Render("Create " + s.typeName), ""}
		lines = append(lines, s.summaryLines()...)
		lines = append(lines,
			"",
			"Submit this resource for creation?",
			"",
			dimStyle.Render("y/enter submit · e edit again · n/esc cancel"),
		)
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
}

func (s *confirmScreen) deleteTargetLines() []string {
	if len(s.deleteRows) == 0 {
		id := s.identifier
		if s.w > 0 {
			id = ansiTruncate(id, s.w)
		}
		return []string{
			dimStyle.Render("identifier:"),
			accentStyle.Render(id),
			"",
		}
	}
	if len(s.deleteRows) == 1 {
		target := s.deleteRows[0]
		lines := []string{
			dimStyle.Render("identifier:"),
			accentStyle.Render(target.Ref.identifier),
		}
		if target.ContextAlias != "" || target.Region != "" {
			lines = append(lines, dimStyle.Render("scope: ")+strings.TrimSpace(target.ContextAlias+" "+target.Region))
		}
		return append(lines, "")
	}
	maxTargets := s.h - 6
	if maxTargets < 1 {
		maxTargets = 1
	}
	lines := []string{dimStyle.Render(fmt.Sprintf("%d marked resources:", len(s.deleteRows)))}
	lines = append(lines, fmt.Sprintf("%-18s  %-12s  %s", "Scope", "Region", "Identifier"))
	shown := len(s.deleteRows)
	if shown > maxTargets {
		shown = maxTargets
	}
	for i := 0; i < shown; i++ {
		target := s.deleteRows[i]
		lines = append(lines, fmt.Sprintf("%-18s  %-12s  %s", target.ContextAlias, target.Region, target.Ref.identifier))
	}
	if shown < len(s.deleteRows) {
		lines = append(lines, dimStyle.Render(fmt.Sprintf("… %d more target(s)", len(s.deleteRows)-shown)))
	}
	return append(lines, "")
}

// updateView renders the edit confirmation: a header, an IMMUTABLE warning when
// the type is replaced on change, the current/desired states side-by-side, and the
// proposed JSON patch. The diff and patch blocks are height-budgeted (with "… N
// more" truncation) so a large resource can't overflow the frame, mirroring
// summaryLines.
func (s *confirmScreen) updateView() string {
	lines := []string{accentStyle.Render("Update " + s.typeName)}
	if s.identifier != "" {
		lines = append(lines, dimStyle.Render("identifier: ")+s.identifier)
	}
	if s.immutable {
		lines = append(lines, errStyle.Render("⚠ IMMUTABLE type: applying changes DELETES and RECREATES the resource."))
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

	lines = append(lines, s.diffLines(diffBudget)...)
	lines = append(lines,
		"",
		dimStyle.Render("JSON Patch:"),
	)
	lines = append(lines, clampBlock(prettyPatch(s.patch), patchBudget, s.w)...)
	lines = append(lines,
		"",
		dimStyle.Render("y/enter submit · e edit again · n/esc cancel"),
	)
	// Clamp every line to the frame width so none can WRAP in the terminal — a
	// wrapped line would add an uncounted on-screen row and push the footer
	// off-frame. The diff rows already fit (two width-split columns); this guards
	// the fixed header/identifier/warning/prompt strings at narrow widths.
	if s.w > 0 {
		for i, ln := range lines {
			lines[i] = ansiTruncate(ln, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// diffLines renders the current → desired change as a git-style unified diff: a
// label, then deletions ("-", red), insertions ("+", green), and unchanged context
// (" ", dim), each truncated to the frame width. The body is capped to maxRows with
// a trailing "… N more" notice so it honours the caller's height budget. Returns
// the label line plus up to maxRows body lines.
func (s *confirmScreen) diffLines(maxRows int) []string {
	if maxRows < 1 {
		maxRows = 1
	}
	out := []string{dimStyle.Render("changes (- current, + desired):")}
	dl := props.UnifiedDiff(s.current, s.desired)
	if len(dl) == 0 {
		return append(out, dimStyle.Render("(no textual difference)"))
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
		out = append(out, styleDiffLine(dl[i], s.w))
	}
	if overflow {
		out = append(out, dimStyle.Render(fmt.Sprintf("… %d more diff line(s)", len(dl)-shown)))
	}
	return out
}

// styleDiffLine renders one unified-diff line: a ±/space marker, the text
// truncated to width as PLAIN text, then the op's color applied (so styling is
// never truncated mid-escape). Deletions are red, insertions green, context dim.
func styleDiffLine(d props.DiffLine, width int) string {
	marker, style := " ", dimStyle
	switch d.Op {
	case props.DiffDelete:
		marker, style = "-", diffDelStyle
	case props.DiffInsert:
		marker, style = "+", diffAddStyle
	}
	text := marker + " " + d.Text
	if width > 0 {
		text = ansiTruncate(text, width)
	}
	return style.Render(text)
}

// clampBlock splits text into lines, truncates each to width, and returns AT MOST
// maxRows lines total: when the content overflows it keeps maxRows-1 lines and a
// trailing "… N more line(s)" notice, so the result never exceeds the caller's
// height budget (the off-by-one that would push the confirm view off-frame).
func clampBlock(text string, maxRows, width int) []string {
	if maxRows < 1 {
		maxRows = 1
	}
	trunc := func(line string) string {
		if width > 0 {
			return ansiTruncate(line, width)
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
	out = append(out, dimStyle.Render(fmt.Sprintf("… %d more line(s)", len(raw)-keep)))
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
func (s *confirmScreen) summaryLines() []string {
	if strings.TrimSpace(s.summary) == "" {
		return []string{dimStyle.Render("(no properties set)")}
	}
	raw := strings.Split(strings.TrimRight(s.summary, "\n"), "\n")
	// Fixed chrome around the summary: title+blank above, blank+prompt+blank+hint
	// below = 6 lines.
	maxLines := s.h - 6
	if maxLines < 1 {
		maxLines = 1
	}
	out := make([]string, 0, len(raw))
	for i, line := range raw {
		if i >= maxLines {
			out = append(out, dimStyle.Render(fmt.Sprintf("… %d more line(s)", len(raw)-i)))
			break
		}
		if s.w > 0 {
			line = ansiTruncate(line, s.w)
		}
		out = append(out, line)
	}
	return out
}

// helpBindings advertises the overlay's live verbs (help-only bindings — the
// actual handling is the literal-key switch in update). help is unioned in by
// helpKeyMap (rendered in shellFooter).
func (s *confirmScreen) helpBindings(m *model) []key.Binding {
	confirmVerb := "confirm"
	if s.kind == confirmCreate || s.kind == confirmUpdate {
		confirmVerb = "submit"
	}
	out := []key.Binding{
		key.NewBinding(key.WithKeys("y"), key.WithHelp("y", confirmVerb)),
	}
	if s.kind == confirmCreate || s.kind == confirmUpdate {
		out = append(out, key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit again")))
	}
	out = append(out, key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")))
	return out
}

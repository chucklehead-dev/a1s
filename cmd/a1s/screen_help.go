package main

// Fullscreen help overlay — '?' opens it from the browser screens and the
// contexts table; esc/q/? close it back to the EXACT prior surface (the prior
// overlay kind is restored, so help over a peek or related modal returns to
// that modal, not the bare screen).
//
// Layout: the shell body box carries the "Help" title (shellBodyTitle); the
// body is grouped sections (General / Resource Table / service-specific),
// each a list of "<key> description (note)" rows, two columns per section
// when the width allows, single column on narrow terminals — a column is
// never half-drawn.
//
// The service-specific sections are DATA-DRIVEN: helpServiceSections returns
// []helpSection, and adding a service hotkey for a future merge is one
// helpRow literal in that table. Bindings render from the live keys.Map
// (m.browse.Session.Keys), so config rebinds show the user's keys.

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// helpScreen is the fullscreen help overlay (overlayHelp). The viewport keeps
// long content scrollable on short terminals. prior is the overlay kind that
// was open when help was invoked, restored on close.
type helpScreen struct {
	vp            viewport.Model
	prior         overlayKind
	width, height int
}

func newHelpScreen() helpScreen {
	return helpScreen{vp: viewport.New()}
}

func (s *helpScreen) setSize(w, h int) {
	s.width = w
	s.height = h
	s.vp.SetWidth(w)
	s.vp.SetHeight(h)
}

func (s *helpScreen) update(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case km.String() == "esc", km.String() == "q",
			key.Matches(km, m.browse.Session.Keys.Help):
			m.closeHelp()
			return nil
		}
	}
	var cmd tea.Cmd
	s.vp, cmd = s.vp.Update(msg)
	return cmd
}

func (s *helpScreen) view(m *model) string {
	// Rebuild on every render: content is a pure function of model state
	// (keys, read-only flag, width), and View renders from a copy — the copy's
	// viewport must carry the fresh content. Scroll bounds on the REAL model
	// come from the openHelp seeding.
	s.vp.SetContent(m.helpScreenContent())
	return s.vp.View()
}

func (s *helpScreen) helpBindings(m *model) []key.Binding {
	// Keys.Help is omitted: helpKeyMap appends it to every footer already.
	return []key.Binding{appkeys.ResourceScroll, m.browse.Session.Keys.Back}
}

// openHelp opens the fullscreen help overlay, remembering the overlay it
// covers; pressing ? while help is open closes it (toggle).
func (m *model) openHelp() tea.Cmd {
	if m.overlay == overlayHelp {
		m.closeHelp()
		return nil
	}
	m.helpOverlay.prior = m.overlay
	m.status = ""
	m.setOverlay(overlayHelp)
	// Seed the live viewport so scroll keys have real bounds immediately.
	m.helpOverlay.vp.SetContent(m.helpScreenContent())
	m.helpOverlay.vp.GotoTop()
	return nil
}

// closeHelp restores the surface help was opened over: the prior overlay kind
// (overlayNone for a bare screen). Deliberately NOT closeOverlay(): that
// would tear down a peek chain help was consulted from.
func (m *model) closeHelp() {
	m.setOverlay(m.helpOverlay.prior)
	m.helpOverlay.prior = overlayNone
}

// ---------------------------------------------------------------------------
// Content
// ---------------------------------------------------------------------------

// helpRow is one binding line: key hint, description, optional dimmed
// constraint note.
type helpRow struct {
	key  string
	desc string
	note string
}

// helpSection is one titled group of rows.
type helpSection struct {
	title string
	rows  []helpRow
}

func bindingRow(b key.Binding, note ...string) helpRow {
	h := b.Help()
	r := helpRow{key: h.Key, desc: h.Desc}
	if len(note) > 0 {
		r.note = note[0]
	}
	return r
}

// helpScreenContent assembles the full help text for the current model state.
func (m *model) helpScreenContent() string {
	w := m.bodyWidth()
	if w < 20 {
		w = 20
	}
	var sb strings.Builder
	if m.readOnly {
		sb.WriteString(m.styles.Err.Render("⚠ mutating actions disabled: read-only mode"))
		sb.WriteString("\n")
	}
	sections := append([]helpSection{
		{title: "General", rows: generalHelpRows(m.browse.Session.Keys)},
		{title: "Resource Table", rows: resourceTableHelpRows(m.browse.Session.Keys)},
	}, helpServiceSections(m.browse.Session.Keys)...)
	// No blank separators: the heading rule line separates sections, and the
	// dense layout keeps every section above the fold at the standard size.
	for _, sec := range sections {
		m.writeHelpSection(&sb, sec, w)
	}
	return sb.String()
}

func generalHelpRows(km keyMap) []helpRow {
	return []helpRow{
		bindingRow(appkeys.ResourceScroll),
		{key: "pgup/pgdn", desc: "page"},
		bindingRow(appkeys.RowMark),
		bindingRow(appkeys.RowMarkRange),
		bindingRow(appkeys.RowClearMarks),
		{key: "/", desc: "filter", note: "! excludes, re: regex, ~ fuzzy"},
		bindingRow(appkeys.RowSort),
		bindingRow(km.Filter),
		{key: "↑/↓", desc: "history", note: "in : and / prompts"},
		bindingRow(km.Help),
		{key: "q!", desc: "quit", note: "from command prompt"},
	}
}

func resourceTableHelpRows(km keyMap) []helpRow {
	return []helpRow{
		bindingRow(appkeys.ResourceYAML),
		bindingRow(km.Copy),
		bindingRow(km.Columns, "t adds a tag:<key> column"),
		bindingRow(appkeys.RelatedRefs, "enter peeks the target"),
		bindingRow(km.Refresh),
		bindingRow(km.Prefetch),
		bindingRow(km.Save),
		bindingRow(km.Create),
		bindingRow(km.Edit),
		bindingRow(km.Delete),
		bindingRow(km.Tag),
		bindingRow(km.Errors, "group browse listing failures"),
	}
}

// helpServiceSections is the data-driven service-specific table. The row-action
// rows (logs, history, SSM session, Lambda invoke) come FROM the ServiceAction
// registry (serviceHelpSections) so a future service merge adds one registry
// entry, not a hand-written branch here. The two help-only rows that are NOT
// row actions — the logs-pane `follow` key and the `:changes` watch-feed
// command — are not registry actions, so they are spliced into the CloudWatch
// section at their shipped positions (after logs, after history) to keep the
// section's content identical.
func helpServiceSections(km keyMap) []helpSection {
	sections := serviceHelpSections(km)
	for i := range sections {
		switch sections[i].title {
		case "CloudWatch & CloudTrail":
			// Registry order within the section is logs, history; splice the
			// help-only rows so the section reads logs, follow, history,
			// :changes, metrics (metrics carries no registry Section — it only
			// ever appeared in the header — so it is documented here).
			sections[i].rows = []helpRow{
				sections[i].rows[0], // logs (from the registry)
				bindingRow(streams.FollowKey, "in the logs pane"),
				sections[i].rows[1], // history (from the registry)
				{key: ":changes", desc: "watch feed", note: "scope change events"},
				bindingRow(km.Metrics, "2×2 chart grid, catalogued types"),
			}
		default:
			// Splice each service's IN-SURFACE keys (inside the object browser,
			// shard table, query viewer, poll modal) so the help screen
			// documents the whole service, not just its drill-in key.
			sections[i].rows = append(sections[i].rows, inSurfaceHelpRows(sections[i].title, km)...)
		}
	}
	return sections
}

// inSurfaceHelpRows returns the keys that live INSIDE a service's sub-surface —
// the ones the resource list never sees but the operator needs once drilled in.
// Documented in the help screen alongside the registry's drill-in row so every
// service hotkey is discoverable. produce keys track the rebindable Produce
// binding's hint while keeping a type-appropriate description.
func inSurfaceHelpRows(section string, km keyMap) []helpRow {
	produce := km.Produce.Help().Key // "+" by default; tracks a rebind
	switch section {
	case "S3":
		return []helpRow{
			{key: "o", desc: "open object", note: "in the object browser"},
			{key: "y", desc: "object metadata (HeadObject)"},
			bindingRow(km.Copy, "presigned GET URL"),
			{key: produce, desc: "new object via $EDITOR"},
			{key: "U", desc: "upload local file"},
			bindingRow(km.Save, "download object to a path"),
			bindingRow(km.Delete, "delete marked objects"),
		}
	case "Kinesis":
		return []helpRow{
			{key: "space", desc: "mark shard", note: "in the shard table"},
			{key: "L", desc: "iterator LATEST (default)"},
			{key: "t", desc: "iterator TRIM_HORIZON"},
			bindingRow(streams.FollowKey, "live follow, in the stream pane"),
			{key: "d", desc: "decode record body"},
			{key: produce, desc: "produce a record"},
		}
	case "DynamoDB":
		return []helpRow{
			{key: "tab", desc: "cycle query field", note: "in the viewer"},
			{key: "enter", desc: "run query"},
			bindingRow(km.Save, "scan (cost-gated)"),
			{key: "y", desc: "item JSON detail"},
			bindingRow(km.Edit, "edit item in $EDITOR"),
			{key: produce, desc: "create item"},
		}
	case "SQS":
		return []helpRow{
			{key: "enter", desc: "submit poll", note: "in the poll modal"},
			{key: "x", desc: "consume (delete) message"},
			{key: produce, desc: "produce a message"},
			{key: "r", desc: "redrive DLQ to source"},
		}
	case "Step Functions":
		return []helpRow{
			{key: produce, desc: "start execution", note: "in the executions pane"},
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Rendering
// ---------------------------------------------------------------------------

// writeHelpSection renders one titled section: a rule-line heading, then the
// rows in two columns when the width fits both fully, else one column. A
// second column is all-or-nothing — it is never partially drawn. Each column
// aligns its own key-hint width so a wide hint in one column does not pad the
// other.
func (m *model) writeHelpSection(sb *strings.Builder, sec helpSection, width int) {
	heading := "── " + sec.title + " "
	if pad := width - lipgloss.Width(heading); pad > 0 {
		heading += strings.Repeat("─", pad)
	}
	sb.WriteString(m.styles.Accent.Render(heading))
	sb.WriteString("\n")

	const colGap = 4
	if len(sec.rows) >= 4 {
		half := (len(sec.rows) + 1) / 2
		left := m.renderHelpRows(sec.rows[:half])
		right := m.renderHelpRows(sec.rows[half:])
		if maxLineWidth(left)+colGap+maxLineWidth(right) <= width {
			cell := lipgloss.NewStyle().Width(maxLineWidth(left) + colGap).Align(lipgloss.Left)
			for i := range left {
				line := cell.Render(left[i])
				if i < len(right) {
					line += right[i]
				}
				sb.WriteString(line + "\n")
			}
			return
		}
	}
	for _, line := range m.renderHelpRows(sec.rows) {
		sb.WriteString(line + "\n")
	}
}

// renderHelpRows renders rows with the key-hint column aligned to the widest
// hint within this set.
func (m *model) renderHelpRows(rows []helpRow) []string {
	keyWidth := 0
	for _, r := range rows {
		keyWidth = max(keyWidth, lipgloss.Width("<"+r.key+">"))
	}
	labelStyle := m.styles.HotkeyLabel.Width(keyWidth).Align(lipgloss.Left)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		line := labelStyle.Render("<"+r.key+">") + " " + m.styles.HotkeyDesc.Render(r.desc)
		if r.note != "" {
			line += " " + m.styles.Dim.Render("("+r.note+")")
		}
		out = append(out, line)
	}
	return out
}

func maxLineWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, lipgloss.Width(l))
	}
	return w
}

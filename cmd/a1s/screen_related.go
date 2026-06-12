package main

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/refs"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
)

// relatedSource identifies the resource whose references the overlay shows:
// its type, its origin-scoped ref, and (once known) its raw Properties JSON.
type relatedSource struct {
	typeName string
	ref      browse.Ref
	json     string
}

// relatedScreen is the related-references overlay: a read-only table of the
// populated inter-resource references (embedded catalog applied to the
// resource's detail JSON), one row per referenced value after array fan-out.
// It renders as a centered modal over the list/detail (overlayRenderCenteredModal,
// the column-picker pattern). Rows whose value is not the target's primary
// identifier render dimmed with a "(secondary key)" marker and are not jumpable.
type relatedScreen struct {
	tbl           table.Model
	src           relatedSource
	rows          []refs.Populated
	loading       bool
	errText       string
	width, height int
	// scan holds the live state of a secondary-key list-scan fallback (see
	// screen_related_scan.go), run only on explicit enter of a non-jumpable
	// row that carries a scannable field.
	scan relatedScan
}

func newRelatedScreen() relatedScreen {
	return relatedScreen{tbl: table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles()))}
}

// open seeds the overlay for one resource. detailJSON is the raw Properties
// JSON when already known (cached detail or an open peek); pass loaded=false
// to render the loading placeholder until populate is called by the detail
// handler.
func (s *relatedScreen) open(m *model, typeName string, ref browse.Ref, detailJSON string, loaded bool) {
	// Re-opening the overlay (a new resource, or chaining from a peek) is a
	// newer action that supersedes any in-flight secondary-key scan.
	s.scan.cancel()
	s.src = relatedSource{typeName: typeName, ref: ref}
	s.errText = ""
	s.loading = !loaded
	s.rows = nil
	if loaded {
		s.populate(m, detailJSON)
		return
	}
	s.rebuildTable(m)
}

// populate applies the catalog to the now-known detail JSON.
func (s *relatedScreen) populate(m *model, detailJSON string) {
	s.src.json = detailJSON
	s.loading = false
	s.rows = refs.Extract(refs.ForType(s.src.typeName), detailJSON)
	s.rebuildTable(m)
}

// fail renders a detail-fetch failure in place of the table.
func (s *relatedScreen) fail(err error) {
	s.loading = false
	s.rows = nil
	s.errText = awserror.Format(err)
}

func (s *relatedScreen) rebuildTable(m *model) {
	rows := make([]table.Row, 0, len(s.rows))
	for _, p := range s.rows {
		field, target, value := p.Field, p.Target, p.Value
		if !p.Jumpable {
			value += " (secondary key)"
			field = m.styles.Dim.Render(field)
			target = m.styles.Dim.Render(target)
			value = m.styles.Dim.Render(value)
		}
		rows = append(rows, table.Row{field, target, value})
	}
	s.tbl.SetRows(nil)
	s.tbl.SetColumns(s.columns())
	s.tbl.SetRows(rows)
	s.tbl.SetHeight(s.tableHeight())
	s.tbl.SetCursor(0)
}

// SetSize receives the BODY dimensions and sizes the table for the centered
// modal frame it renders inside (overlayRenderCenteredModal), mirroring the
// column picker: the table gets the modal's content width, and the height
// cap leaves room for the modal title line, its separator, and the borders.
func (s *relatedScreen) setSize(w, h int) {
	s.width, s.height = tuimodal.ContentWidth(w), h
	s.tbl.SetWidth(s.width)
	s.tbl.SetHeight(s.tableHeight())
	s.tbl.SetColumns(s.columns())
}

// tableHeight tracks the row count so the modal box hugs its content, capped
// to leave room for the title line, its blank separator, and the frame.
func (s *relatedScreen) tableHeight() int {
	max := s.height - 4
	if max < 2 {
		max = 2 // bubbles table floor: header + one viewport line
	}
	want := len(s.rows) + 1
	if want > max {
		want = max
	}
	if want < 2 {
		want = 2
	}
	return want
}

func (s *relatedScreen) columns() []table.Column {
	w := s.width
	if w <= 0 {
		w = tuimodal.ContentWidth(0)
	}
	// The Identifier column gets the widest share: it carries the value the
	// jump fetches plus the "(secondary key)" marker; type names truncate
	// more gracefully.
	const target = 30
	rest := w - target
	field := rest * 2 / 5
	if field < 14 {
		field = 14
	}
	value := rest - field
	if value < 16 {
		value = 16
	}
	return []table.Column{
		{Title: "Field", Width: field},
		{Title: "Target Type", Width: target},
		{Title: "Identifier", Width: value},
	}
}

// selected returns the populated reference under the cursor.
func (s *relatedScreen) selected() (refs.Populated, bool) {
	c := s.tbl.Cursor()
	if c < 0 || c >= len(s.rows) {
		return refs.Populated{}, false
	}
	return s.rows[c], true
}

func (s *relatedScreen) update(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "esc":
			// A running secondary-key scan is aborted by esc first; the next
			// esc closes the overlay. This keeps esc a single, predictable
			// "stop the current thing" gesture.
			if s.scan.active {
				s.scan.cancel()
				m.status = "search cancelled"
				m.spinnerActive = m.fetch != nil && !m.fetch.Idle()
				return nil
			}
			// Opened from a peek (chaining): esc returns to that peek rather
			// than tearing the whole chain down.
			if len(m.peeks) > 0 {
				m.setOverlay(overlayPeek)
				return nil
			}
			return m.goBack()
		case "enter":
			return m.openPeekFromRelated()
		}
	}
	var cmd tea.Cmd
	s.tbl, cmd = s.tbl.Update(msg)
	return cmd
}

// view renders the modal content. The first line is the modal frame's title
// (tuimodal.TitleAndBody splits it off); the list/detail/peek underneath
// stays visible behind the centered box.
func (s *relatedScreen) view(m *model) string {
	var body string
	switch {
	case s.errText != "":
		body = m.styles.Err.Render("⚠ could not load resource detail:\n\n" + s.errText)
	case s.loading:
		body = m.styles.Dim.Render("loading detail…")
	case len(s.rows) == 0:
		body = m.styles.Dim.Render("no populated references")
	default:
		body = s.tbl.View()
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		m.styles.Accent.Render("Related references"),
		"",
		body,
	)
}

func (s *relatedScreen) helpBindings(m *model) []key.Binding {
	km := m.browse.Session.Keys
	return []key.Binding{km.Up, km.Down, keys.RelatedPeek, km.Back}
}

// matchesDetail reports whether a streamed detail result is the one this
// overlay is waiting for (same row ref; same type when the stamp carries one).
func (s *relatedScreen) matchesDetail(ref browse.Ref, stampType string) bool {
	if !s.loading || !s.src.ref.Matches(ref) {
		return false
	}
	return stampType == "" || stampType == s.src.typeName
}

// openRelated opens the related-references overlay for the active resource:
// the open detail resource on the detail screen, else the selected list row.
// A cached detail (even an empty one) extracts immediately; otherwise the
// detail is priority-fetched and the overlay populates when it lands. No-op
// without a target.
func (m *model) openRelated() tea.Cmd {
	if m.aws == nil || m.aws.typeName == "" {
		return nil
	}
	ref := m.activeResourceRef()
	if ref.Identifier == "" {
		return nil
	}
	typeName := m.aws.typeName
	m.status = ""
	if m.fetch != nil {
		if raw, ok := m.fetch.Cached(ref.Scope.CacheKey(), typeName, ref.Identifier); ok {
			m.related.open(m, typeName, ref, raw, true)
			m.setOverlay(overlayRelated)
			return nil
		}
	}
	m.related.open(m, typeName, ref, "", false)
	m.setOverlay(overlayRelated)
	req, err := m.detailRequestForRef(ref, true)
	if err != nil {
		m.related.fail(err)
		return nil
	}
	m.fetch.EnqueueDetailRequestPriority(req)
	m.spinnerActive = true
	return m.spinner.Tick
}

// relatedKey is the literal related-references hotkey ('o'), help-modelled by
// keys.RelatedRefs. Literal like 'y' (YAML): not part of the rebindable set.
func relatedKey(msg tea.KeyPressMsg) bool {
	return msg.Key().Mod == 0 && msg.String() == "o"
}

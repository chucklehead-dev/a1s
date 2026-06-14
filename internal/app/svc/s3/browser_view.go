package s3

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/table"
	"github.com/dustin/go-humanize"
)

// browserColumns is the default object-table column set (clarification: agent-
// chosen). The mark glyph column is unlabeled and fixed-width; HeadObject
// metadata extras (ETag/ContentType/SSE/user-metadata) are added through the
// column-picker mechanism app-side and are not part of this default.
var browserHeaders = []string{"", "Key", "Size", "LastModified", "StorageClass"}

// rebuildRows projects the visible entries into table columns + rows and sizes
// the table to the current viewport.
func (s *BrowserScreen) rebuildRows() {
	vis := s.visibleEntries()
	rows := make([]table.Row, 0, len(vis))
	for _, e := range vis {
		rows = append(rows, s.row(e))
	}
	s.Tbl.SetColumns(s.columns())
	s.Tbl.SetRows(rows)
	if c := s.Tbl.Cursor(); c < 0 || c >= len(rows) {
		s.Tbl.SetCursor(maxInt(0, len(rows)-1))
	}
}

// row builds one table row for an entry. Folders show a trailing-slash key and
// blank size/modified/class; objects show a humanized size, RFC3339-ish time,
// and storage class. A marked object carries a leading glyph.
func (s *BrowserScreen) row(e Entry) table.Row {
	mark := " "
	if !e.IsPrefix && s.marked[e.Key] {
		mark = "●"
	}
	key := s.relativeKey(e)
	if e.IsPrefix {
		return table.Row{mark, key, "", "", ""}
	}
	return table.Row{mark, key, humanize.Bytes(uint64(e.Size)), formatTime(e.LastModified), e.StorageClass}
}

// columns sizes the columns to the table width, giving Key the slack.
func (s *BrowserScreen) columns() []table.Column {
	w := s.width
	if w <= 0 {
		w = 100
	}
	// fixed widths for mark / size / time / class; Key absorbs the remainder.
	const markW, sizeW, timeW, classW = 2, 10, 20, 14
	keyW := w - (markW + sizeW + timeW + classW) - 6 // borders/padding slack
	if keyW < 12 {
		keyW = 12
	}
	return []table.Column{
		{Title: browserHeaders[0], Width: markW},
		{Title: browserHeaders[1], Width: keyW},
		{Title: browserHeaders[2], Width: sizeW},
		{Title: browserHeaders[3], Width: timeW},
		{Title: browserHeaders[4], Width: classW},
	}
}

// SetSize stores the viewport size and re-sizes the table (leaving room for the
// header/breadcrumb + footer the shell composites around it).
func (s *BrowserScreen) SetSize(w, h int) {
	s.width = w
	s.height = h
	s.Tbl.SetWidth(w)
	bodyH := h - 4
	if bodyH < 3 {
		bodyH = 3
	}
	s.Tbl.SetHeight(bodyH)
	s.rebuildRows()
}

// View renders the browser: a breadcrumb header line, the object table, and a
// trailing hint/status line. The shell composites chrome around it.
func (s *BrowserScreen) View() string {
	var b strings.Builder
	b.WriteString(s.headerLine())
	b.WriteByte('\n')
	b.WriteString(s.Tbl.View())
	if foot := s.footLine(); foot != "" {
		b.WriteByte('\n')
		b.WriteString(foot)
	}
	return b.String()
}

// ViewWithPrompt renders the browser body, replacing the footer with the active
// write prompt when one is open (key/path entry or delete confirm).
func (c *Component) BrowserView() string {
	if c.Prompt.Active() {
		var b strings.Builder
		b.WriteString(c.Browser.headerLine())
		b.WriteByte('\n')
		b.WriteString(c.Browser.Tbl.View())
		b.WriteByte('\n')
		b.WriteString(c.Prompt.View())
		return b.String()
	}
	return c.Browser.View()
}

func (s *BrowserScreen) headerLine() string {
	crumb := strings.Join(s.Breadcrumb(), " › ")
	header := "s3://" + crumb
	if s.filtering || s.filter != "" {
		header += "  /" + s.filter
	}
	if s.ScopeLabel != "" {
		header += "   [" + s.ScopeLabel + "]"
	}
	return s.Session().Styles.Crumb.Render(header)
}

func (s *BrowserScreen) footLine() string {
	switch {
	case s.Err != "":
		return s.Session().Styles.Err.Render("⚠ " + s.Err)
	case s.Loading:
		return s.Session().Styles.Dim.Render("loading…")
	default:
		n := len(s.visibleEntries())
		note := fmt.Sprintf("%d entries", n)
		if mc := s.MarkedCount(); mc > 0 {
			note += fmt.Sprintf(" · %d marked", mc)
		}
		if s.nextToken != "" {
			note += " · more…"
		}
		return s.Session().Styles.Dim.Render(note)
	}
}

// Session is set by the Component when wiring the screen; the browser reads
// Styles through it. It is assigned in OpenBrowser so the screen always renders
// against the live, scope-accented styles.
func (s *BrowserScreen) Session() Session { return s.session }

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

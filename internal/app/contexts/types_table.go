package contexts

// This file owns the `types` context table (TableTypes): the full, sorted
// catalogue of known CloudFormation resource types with their description,
// deprecation status, mutability, and supported operations. It mirrors the
// sibling read-mostly context tables (aliases/credentials/scope) on the base
// table mode, adding only the `/` picker filter (the catalogue is the
// large-row case the filter was built for) and per-row Faint rendering when a
// scope is active and the type is enabled nowhere in it.
//
// Capability data is derived, not fetched: mutability and operations come from
// the type's CloudFormation ProvisioningType exactly as the create block and
// edit warning already do, so opening the table issues NO new AWS calls. The
// Host assembles each row from already-cached data (the global type list, the
// per-scope enabled lists, and the on-disk type-description cache); cells that
// have no cached description simply render blank until a DescribeType for that
// type lands through the normal create/edit/column-picker paths.

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// TypeRow is one assembled catalogue row. The Host fills it from cached data
// (no AWS calls): Name from the global type list, Description/Status/
// ProvisioningType from the type-description cache when present (blank when not
// yet cached), and EnabledInScope from the active scope's per-region enabled
// lists (the union across a group's members). ScopeActive reports whether any
// scope is active at all — when false nothing is Faint.
type TypeRow struct {
	Name             string
	Description      string
	Status           string // DescribeType DeprecatedStatus ("" or "LIVE" render as live)
	ProvisioningType string // FULLY_MUTABLE / IMMUTABLE / NON_PROVISIONABLE / ""
	EnabledInScope   bool
	ScopeActive      bool
}

// faint reports whether the row should render dimmed: a scope is active and the
// type is enabled nowhere in it. No active scope never dims.
func (r TypeRow) faint() bool { return r.ScopeActive && !r.EnabledInScope }

// statusCell normalises the deprecation status for display. AWS reports
// LIVE / DEPRECATED; an empty/LIVE status shows as "live".
func (r TypeRow) statusCell() string {
	switch strings.ToUpper(strings.TrimSpace(r.Status)) {
	case "", "LIVE":
		return "live"
	case "DEPRECATED":
		return "deprecated"
	default:
		return strings.ToLower(strings.TrimSpace(r.Status))
	}
}

// mutabilityCell maps the provisioning type to a human label.
func (r TypeRow) mutabilityCell() string {
	switch strings.ToUpper(strings.TrimSpace(r.ProvisioningType)) {
	case "FULLY_MUTABLE":
		return "mutable"
	case "IMMUTABLE":
		return "immutable"
	case "NON_PROVISIONABLE":
		return "read-only"
	default:
		return "unknown"
	}
}

// operationsCell encodes the supported operations as a fixed-position LRCUD
// string — List, Read, Create, Update, Delete — with '-' for an unsupported
// operation. List and Read are always available; the rest derive from the
// provisioning type exactly as the mutation flows gate themselves:
//   - FULLY_MUTABLE     → LRCUD (full CRUD)
//   - IMMUTABLE         → LRC-D (no in-place update; delete+recreate)
//   - NON_PROVISIONABLE → LR--- (list/read only)
//   - unknown/uncached  → LR??? (create/update/delete not yet known)
func (r TypeRow) operationsCell() string {
	switch strings.ToUpper(strings.TrimSpace(r.ProvisioningType)) {
	case "FULLY_MUTABLE":
		return "LRCUD"
	case "IMMUTABLE":
		return "LRC-D"
	case "NON_PROVISIONABLE":
		return "LR---"
	default:
		return "LR???"
	}
}

// typeCatalogRows fetches the assembled catalogue from the Host and sorts it by
// type name so the table is stable across reloads. The returned TypeRow slice
// is the source of truth the filter projects from; index i of the slice aligns
// with base row i.
func typeCatalogRows(h Host) []TypeRow {
	rows := append([]TypeRow(nil), h.TypeCatalog()...)
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Name < rows[j].Name
	})
	return rows
}

// typeRowCells builds the plain (unstyled) cell slice for one catalogue row —
// the filter match source AND the basis for the rendered row.
func typeRowCells(tr TypeRow) []string {
	return []string{
		tr.Name,
		tr.Description,
		tr.statusCell(),
		tr.mutabilityCell(),
		tr.operationsCell(),
	}
}

// RebuildTypeRows re-renders the types table from TypeRows (tests inject rows
// directly, then call this — mirroring SSORoleFlow.RebuildRows).
func (c *Component) RebuildTypeRows() { c.rebuildTypeRows() }

// rebuildTypeRows re-renders the types table. It matches the filter against the
// plain cell text of TypeRows (the source of truth), then renders only the
// surviving rows — applying the dim style to faint rows after matching, so the
// dim escape never interferes with filtering and a faint row still matches its
// plain text.
func (c *Component) rebuildTypeRows() {
	s := &c.Table
	q := strings.TrimSpace(s.TypeFilter.Query())
	var spec filterspec.Spec
	filtering := q != ""
	if filtering {
		spec = filterspec.Parse(q)
	}
	rows := make([]table.Row, 0, len(s.TypeRows))
	visible := make([]int, 0, len(s.TypeRows))
	for i, tr := range s.TypeRows {
		cells := typeRowCells(tr)
		if filtering && !spec.Match(cells) {
			continue
		}
		if tr.faint() {
			for j, cell := range cells {
				cells[j] = c.Session.Styles.Dim.Render(cell)
			}
		}
		rows = append(rows, table.Row(cells))
		visible = append(visible, i)
	}
	s.TypeVisible = visible
	s.Rows = rows
	tableview.ReplaceData(&s.Tbl, s.columns(), rows)
}

// typeNameWidth sizes the Type column to the longest type name, clamped to a
// share of the table so Description always keeps room. Names are plain text
// (the dim escape rides on the rendered rows, not TypeRows).
func (s *TableScreen) typeNameWidth(tableW int) int {
	maxWidth := tableW - (11 + 11 + 6 + 20) // status+mutability+ops+description floor
	if maxWidth < 16 {
		maxWidth = 16
	}
	rows := make([]table.Row, 0, len(s.TypeRows))
	for _, tr := range s.TypeRows {
		rows = append(rows, table.Row{tr.Name})
	}
	return fitColumnWidth("Type", rows, 0, 20, maxWidth)
}

// typeAtTypeRow resolves the selected catalogue row's type name through the
// filter projection (TypeVisible maps a visible cursor back to TypeRows).
func (c *Component) typeAtTypeRow(cursor int) (string, bool) {
	s := &c.Table
	if cursor < 0 || cursor >= len(s.TypeVisible) {
		return "", false
	}
	idx := s.TypeVisible[cursor]
	if idx < 0 || idx >= len(s.TypeRows) {
		return "", false
	}
	return s.TypeRows[idx].Name, true
}

// handleTypeFilterKey drives the types table's `/` inline filter, mirroring the
// SSO role picker: `/` opens the entry, each char narrows live, esc clears a
// non-empty query (first press) then closes the entry (second press), enter
// commits. handled=false lets the key fall through to the base table.
func (c *Component) handleTypeFilterKey(_ Host, km tea.KeyPressMsg) (tea.Cmd, bool) {
	s := &c.Table
	if !s.TypeFilter.Active() {
		if km.String() == "/" {
			s.TypeFilter.Open()
			c.rebuildTypeRows()
			return nil, true
		}
		return nil, false
	}
	switch km.String() {
	case "esc":
		if s.TypeFilter.input.Value() != "" {
			s.TypeFilter.input.SetValue("")
			s.TypeFilter.query = ""
			c.rebuildTypeRows()
			return nil, true
		}
		s.TypeFilter.Reset()
		c.rebuildTypeRows()
		return nil, true
	case "enter":
		s.TypeFilter.Commit()
		c.rebuildTypeRows()
		return nil, true
	}
	_, cmd := s.TypeFilter.input.Update(km)
	c.rebuildTypeRows()
	return cmd, true
}

// typeTableView frames the types table with its filter chrome: the inline
// filter-entry line when open (or the committed [/query] hint), then the table
// (or an empty/no-match notice).
func (c *Component) typeTableView() string {
	s := &c.Table
	var lines []string
	if line := s.TypeFilter.promptLine(); line != "" {
		lines = append(lines, line)
	} else if q := strings.TrimSpace(s.TypeFilter.Query()); q != "" {
		lines = append(lines, c.Session.Styles.Dim.Render("filter [/"+q+"]"))
	}
	switch {
	case len(s.TypeRows) == 0:
		lines = append(lines, c.Session.Styles.Dim.Render(s.emptyMessage()))
	case len(s.Rows) == 0:
		lines = append(lines, c.Session.Styles.Dim.Render("no types match the filter"))
	default:
		lines = append(lines, s.Tbl.View())
	}
	return strings.Join(lines, "\n")
}

// selectTypeAtCursor makes the cursor row's type the active type and routes:
// with a scope active it opens that scope's resource table on the new type;
// with no scope active it opens the scope table to choose one (remembering the
// type). Both outcomes are the Host's existing activation paths — the same the
// `<type> <scope>` palette command and startup scope activation already use.
func (c *Component) selectTypeAtCursor(h Host) tea.Cmd {
	typeName, ok := c.typeAtTypeRow(c.Table.Tbl.Cursor())
	if !ok || strings.TrimSpace(typeName) == "" {
		return nil
	}
	return h.SelectType(typeName)
}

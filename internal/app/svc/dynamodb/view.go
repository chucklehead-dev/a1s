package dynamodb

import (
	"encoding/json"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// View renders the DynamoDB viewer overlay. Pure read of component state.
func (c *Component) View() string {
	st := c.Styles
	var lines []string
	switch c.Phase {
	case PhaseLoadingSchema:
		lines = []string{
			st.Accent.Render("DynamoDB — " + c.Session.TableName),
			"",
			"Loading table schema…",
		}
	case PhaseQueryForm:
		lines = c.queryFormLines(st)
	case PhaseScanWarning:
		lines = c.scanWarningLines(st)
	case PhaseResults:
		lines = c.resultsLines(st)
	case PhaseItemDetail:
		lines = c.itemDetailLines(st)
	case PhaseEditing:
		lines = []string{
			st.Accent.Render("DynamoDB — " + c.Session.TableName),
			"",
			"Opening editor…",
		}
	case PhaseConfirmWrite:
		lines = c.confirmWriteLines(st)
	case PhaseWriting:
		lines = []string{
			st.Accent.Render("DynamoDB — " + c.Session.TableName),
			"",
			"Writing item…",
		}
	case PhaseSavePath:
		lines = c.savePathLines(st)
	}
	if c.StatusNote != "" {
		lines = append(lines, "", st.Err.Render("⚠ "+c.StatusNote))
	}
	if c.w > 0 {
		for i, line := range lines {
			lines[i] = theme.Truncate(line, c.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (c *Component) queryFormLines(st theme.Styles) []string {
	schema, _ := c.Session.SchemaCache[c.Session.TableName]
	activeSchema := c.ActiveSchema()

	lines := []string{
		st.Accent.Render("DynamoDB — " + c.Session.TableName),
		"",
	}

	// GSI selector.
	if len(schema.GSIs) > 0 {
		indexLabel := "Base table"
		if c.QueryForm.IndexName != "" {
			indexLabel = "GSI: " + c.QueryForm.IndexName
		}
		lines = append(lines, st.Dim.Render("Index:  ")+indexLabel)
		var gsiNames []string
		for _, g := range schema.GSIs {
			gsiNames = append(gsiNames, g.Name)
		}
		lines = append(lines, st.Dim.Render("        (tab to cycle: base, "+strings.Join(gsiNames, ", ")+")"))
		lines = append(lines, "")
	}

	// PK field.
	pkLabel := activeSchema.PK
	if pkLabel == "" {
		pkLabel = "PK"
	}
	pkLine := st.Dim.Render(fmt.Sprintf("%-10s", pkLabel+":")) + " " + c.QueryForm.PKValue
	if c.QueryForm.FocusedField == "pk" {
		pkLine = st.Accent.Render(fmt.Sprintf("%-10s", pkLabel+":")) + " " + c.QueryForm.PKValue + "_"
	}
	lines = append(lines, pkLine)

	// SK field (only if table/GSI has SK).
	if activeSchema.SK != "" {
		skLabel := activeSchema.SK
		skOpLabel := c.QueryForm.SKOp
		if skOpLabel == "" {
			skOpLabel = "(any)"
		}
		skLine := st.Dim.Render(fmt.Sprintf("%-10s", skLabel+":")) + " " + skOpLabel + " " + c.QueryForm.SKValue
		if c.QueryForm.FocusedField == "sk_op" {
			skLine = st.Accent.Render(fmt.Sprintf("%-10s", skLabel+":")) + " " + skOpLabel + "_ " + c.QueryForm.SKValue
		} else if c.QueryForm.FocusedField == "sk_val" {
			skLine = st.Dim.Render(fmt.Sprintf("%-10s", skLabel+":")) + " " + skOpLabel + " " + c.QueryForm.SKValue + "_"
		}
		lines = append(lines, skLine)
	}

	if c.QueryForm.Err != "" {
		lines = append(lines, "", st.Err.Render("⚠ "+c.QueryForm.Err))
	}

	lines = append(lines,
		"",
		st.Dim.Render("enter query · S scan · tab next field · esc close"),
	)
	return lines
}

func (c *Component) scanWarningLines(st theme.Styles) []string {
	return []string{
		st.Accent.Render("DynamoDB — " + c.Session.TableName),
		"",
		st.Err.Render("⚠ Scan reads the entire table — this can be expensive"),
		"",
		"This will read up to 1 MB of data (1-page cap).",
		"Load-more fetches subsequent pages.",
		"",
		st.Dim.Render("y/enter confirm scan · n/esc cancel"),
	}
}

func (c *Component) resultsLines(st theme.Styles) []string {
	schema := c.ActiveSchema()
	lines := []string{
		st.Accent.Render("DynamoDB — " + c.Session.TableName),
		"",
	}
	if len(c.Items) == 0 {
		lines = append(lines, st.Dim.Render("No items found."))
	} else {
		// Header row.
		pkCol := schema.PK
		if pkCol == "" {
			pkCol = "PK"
		}
		header := fmt.Sprintf("%-4s  %-24s", "#", pkCol)
		if schema.SK != "" {
			header += fmt.Sprintf("  %-24s", schema.SK)
		}
		lines = append(lines, st.Dim.Render(header))
		sep := 80
		if c.w > 4 && c.w-2 < sep {
			sep = c.w - 2
		}
		lines = append(lines, st.Dim.Render(strings.Repeat("─", sep)))

		// Item rows.
		for i, item := range c.Items {
			skPart := ""
			if schema.SK != "" {
				skPart = fmt.Sprintf("  %-24s", truncStr(item.SKValue, 24))
			}
			row := fmt.Sprintf("%-4d  %-24s%s", i+1, truncStr(item.PKValue, 24), skPart)
			if i == c.SelectedIndex {
				row = st.Accent.Render(row)
			}
			lines = append(lines, row)
		}
	}

	if c.HasMore {
		lines = append(lines, "", st.Dim.Render(fmt.Sprintf("(%d items loaded) m load more", len(c.Items))))
	}
	// The create/save hints follow the rebindable bindings (produce default
	// '+', save default ctrl+s); U creates from a picked JSON file.
	lines = append(lines, "", st.Dim.Render(
		"y detail · e edit · "+c.Keys.Produce.Help().Key+" create · U from file · "+
			c.Keys.Save.Help().Key+" save · esc back to form"))
	return lines
}

func (c *Component) savePathLines(st theme.Styles) []string {
	return []string{
		st.Accent.Render("DynamoDB — save item — " + c.Session.TableName),
		"",
		st.Dim.Render("Save the selected item JSON to a local file."),
		"",
		st.Dim.Render("Path: ") + c.SavePromptValue() + "▌",
		"",
		st.Dim.Render("enter save · esc cancel"),
	}
}

func (c *Component) itemDetailLines(st theme.Styles) []string {
	if c.DetailItem == nil {
		return []string{st.Err.Render("no item selected")}
	}
	lines := []string{
		st.Accent.Render("DynamoDB item — " + c.Session.TableName),
		"",
	}
	// Pretty-print each attribute in column order.
	for _, col := range c.AllColumns {
		if av, ok := c.DetailItem.Attrs[col]; ok {
			val := attrValueToAny(av)
			var valStr string
			if b, err := json.Marshal(val); err == nil {
				valStr = string(b)
			} else {
				valStr = fmt.Sprintf("%v", val)
			}
			lines = append(lines, st.Dim.Render(col+": ")+valStr)
		}
	}
	lines = append(lines, "", st.Dim.Render("esc back"))
	return lines
}

func (c *Component) confirmWriteLines(st theme.Styles) []string {
	op := c.Write.Op
	title := "Edit item"
	if op == "create" {
		title = "Create item"
	}
	lines := []string{
		st.Accent.Render("DynamoDB — " + c.Session.TableName),
		st.Dim.Render(title),
		"",
	}
	if op == "edit" && c.DiffBefore != "" {
		lines = append(lines, st.Dim.Render("Before:"))
		for _, l := range strings.Split(truncStr(c.DiffBefore, 300), "\n") {
			lines = append(lines, "  "+l)
		}
		lines = append(lines, "", st.Dim.Render("After:"))
		for _, l := range strings.Split(truncStr(c.DiffAfter, 300), "\n") {
			lines = append(lines, "  "+l)
		}
	} else {
		lines = append(lines, st.Dim.Render("New item:"))
		for _, l := range strings.Split(truncStr(c.DiffAfter, 400), "\n") {
			lines = append(lines, "  "+l)
		}
	}
	lines = append(lines, "", st.Dim.Render("y/enter confirm · n/esc cancel"))
	return lines
}

func truncStr(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}

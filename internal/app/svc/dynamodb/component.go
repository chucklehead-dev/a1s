package dynamodb

import (
	"context"
	"sort"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// Phase is the viewer's interaction step.
type Phase int

const (
	// PhaseQueryForm: the query-first form is open for PK / SK condition entry.
	PhaseQueryForm Phase = iota
	// PhaseLoadingSchema: awaiting DescribeTable before showing the form.
	PhaseLoadingSchema
	// PhaseResults: showing query/scan item list.
	PhaseResults
	// PhaseScanWarning: confirm overlay before first scan page.
	PhaseScanWarning
	// PhaseItemDetail: item JSON detail view ('y').
	PhaseItemDetail
	// PhaseEditing: $EDITOR open for edit/create flow.
	PhaseEditing
	// PhaseConfirmWrite: diff/confirm before PutItem.
	PhaseConfirmWrite
	// PhaseWriting: waiting on PutItem.
	PhaseWriting
	// PhaseSavePath: an inline path prompt is open to save the selected item
	// JSON to a local file (ctrl+s, a read action).
	PhaseSavePath
)

// ItemRow is one loaded DynamoDB item for display.
type ItemRow struct {
	// PKValue is the partition key value (always present).
	PKValue string
	// SKValue is the sort key value (empty for tables without SK).
	SKValue string
	// Attrs is the full attribute map for this item.
	Attrs map[string]dbtypes.AttributeValue
	// AttrJSON is the JSON representation for the detail view.
	AttrJSON string
}

// QueryForm holds the user's query form input.
type QueryForm struct {
	// PKValue is the partition key value the user typed.
	PKValue string
	// SKOp is the sort-key condition operator string ("", "=", "begins_with",
	// "between", "<", ">", "<=", ">=").
	SKOp string
	// SKValue is the sort-key condition value.
	SKValue string
	// SKValue2 is the upper bound for "between".
	SKValue2 string
	// IndexName is the GSI name, empty for the base table.
	IndexName string
	// FocusedField is the name of the currently focused field.
	FocusedField string
	// Err is a validation error surfaced inline.
	Err string
}

// WriteSession holds the transient state of one edit/create → PutItem flow.
// The temp file being edited is tracked by the component's shared editor
// flow (editbuf.Flow), not here.
type WriteSession struct {
	Active bool
	// Op is "edit" or "create".
	Op string
	// OriginalJSON is the item's JSON before editing (edit) or "" (create).
	OriginalJSON string
	// NewJSON is the validated new item JSON (set before confirm).
	NewJSON string
}

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Keys    keys.Map
	Styles  theme.Styles

	// Gen is bumped on every open/refresh/close to stale-guard async results.
	Gen int

	// Phase is the current viewer interaction step.
	Phase Phase

	// QueryForm holds the active query form state.
	QueryForm QueryForm

	// Items is the loaded item list (query or scan results).
	Items []ItemRow
	// AllColumns is the union of attribute names seen across loaded items, in
	// stable order (PK/SK pinned first, then alphabetical).
	AllColumns []string
	// LastKey is the ExclusiveStartKey for the next page (nil when no more).
	LastKey map[string]dbtypes.AttributeValue
	// HasMore reports whether a load-more page is available.
	HasMore bool
	// ScanID is the current scan session ID (bumped on each scan start).
	ScanID int
	// QueryID is the current query session ID.
	QueryID int
	// OpID is the current PutItem/DeleteItem operation ID.
	OpID int

	// SelectedIndex is the cursor position in the results list.
	SelectedIndex int

	// DetailItem is the item being shown in PhaseItemDetail.
	DetailItem *ItemRow

	// Write is the active edit/create write session.
	Write WriteSession

	// editor is the shared $EDITOR round-trip for the write flow (temp file,
	// stale guard, strip, cleanup — see editbuf.Flow).
	editor editbuf.Flow

	// savePrompt is the inline path prompt for saving the selected item JSON to
	// a local file (PhaseSavePath); saveBody is the JSON captured when it opened.
	savePrompt tuiprompt.Model
	saveBody   string

	// DiffBefore / DiffAfter are the pre-confirm diff text for the write
	// confirm phase.
	DiffBefore string
	DiffAfter  string

	// StatusNote is a transient note shown in the viewer (stale-guard notices,
	// validation errors, etc.).
	StatusNote string

	w, h int
}

// Options are Component construction inputs.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value state.
func New(o Options) Component {
	return Component{
		Keys:       o.Keys,
		Styles:     o.Styles,
		savePrompt: tuiprompt.New(),
	}
}

// Open opens the DynamoDB viewer for tableName using client. It bumps the
// generation and begins DescribeTable to resolve the key schema.
func (c *Component) Open(h Host, sess Session) tea.Cmd {
	c.Session = sess
	c.Gen++
	c.Phase = PhaseLoadingSchema
	c.Items = nil
	c.AllColumns = nil
	c.LastKey = nil
	c.HasMore = false
	c.SelectedIndex = 0
	c.Write = WriteSession{}
	c.DetailItem = nil
	c.QueryForm = QueryForm{FocusedField: "pk"}
	c.StatusNote = ""
	c.saveBody = ""
	c.savePrompt.Blur()

	// Check schema cache first.
	if schema, ok := sess.SchemaCache[sess.TableName]; ok {
		c.Phase = PhaseQueryForm
		c.QueryForm.IndexName = "" // base table
		return c.applySchema(schema)
	}

	h.SetStatus("describing " + sess.TableName + "…")
	return tea.Batch(h.SetBusy(true), c.describeTableCmd())
}

// describeTableCmd issues DescribeTable asynchronously.
func (c *Component) describeTableCmd() tea.Cmd {
	gen := c.Gen
	tableName := c.Session.TableName
	client := c.Session.Client
	return func() tea.Msg {
		out, err := client.DescribeTable(context.Background(), &dynamodb.DescribeTableInput{
			TableName: aws.String(tableName),
		})
		if err != nil {
			return SchemaReadyMsg{Gen: gen, TableName: tableName, Err: err}
		}
		schema := parseTableSchema(out)
		return SchemaReadyMsg{Gen: gen, TableName: tableName, Schema: schema}
	}
}

// HandleSchemaReady handles the DescribeTable result.
func (c *Component) HandleSchemaReady(h Host, msg SchemaReadyMsg) tea.Cmd {
	if msg.Gen != c.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		h.SetStatus("⚠ DescribeTable failed: " + msg.Err.Error())
		h.CloseDynamoOverlay()
		return nil
	}
	// Cache the schema.
	c.Session.SchemaCache[msg.TableName] = msg.Schema
	c.Phase = PhaseQueryForm
	h.SetStatus("")
	return c.applySchema(msg.Schema)
}

// applySchema configures the query form with the resolved schema.
func (c *Component) applySchema(schema TableSchema) tea.Cmd {
	// Nothing async here; just update form labels.
	_ = schema
	return nil
}

// ActiveSchema returns the key schema for the active index (base table or GSI).
func (c *Component) ActiveSchema() TableSchema {
	schema, _ := c.Session.SchemaCache[c.Session.TableName]
	if c.QueryForm.IndexName == "" {
		return schema
	}
	for _, gsi := range schema.GSIs {
		if gsi.Name == c.QueryForm.IndexName {
			return TableSchema{
				PK:     gsi.PK,
				SK:     gsi.SK,
				PKType: gsi.PKType,
				SKType: gsi.SKType,
			}
		}
	}
	return schema
}

// OpenItemDetail opens the item detail view ('y') for the selected item.
func (c *Component) OpenItemDetail() {
	if c.SelectedIndex < 0 || c.SelectedIndex >= len(c.Items) {
		return
	}
	c.DetailItem = &c.Items[c.SelectedIndex]
	c.Phase = PhaseItemDetail
}

// CloseItemDetail returns from item detail to the results list.
func (c *Component) CloseItemDetail() {
	c.DetailItem = nil
	c.Phase = PhaseResults
}

// Close closes the viewer and clears all state.
func (c *Component) Close(h Host) {
	c.clearTempFile()
	c.Gen++
	c.Phase = PhaseQueryForm
	c.Items = nil
	c.AllColumns = nil
	c.LastKey = nil
	c.HasMore = false
	c.Write = WriteSession{}
	c.DetailItem = nil
	h.SetBusy(false)
	h.CloseDynamoOverlay()
}

// CursorUp moves the results cursor up.
func (c *Component) CursorUp() {
	if c.SelectedIndex > 0 {
		c.SelectedIndex--
	}
}

// CursorDown moves the results cursor down.
func (c *Component) CursorDown() {
	if c.SelectedIndex < len(c.Items)-1 {
		c.SelectedIndex++
	}
}

// Activity returns the current activity text for the shell status.
func (c *Component) Activity() string {
	if c.Phase == PhaseLoadingSchema {
		return "describing table…"
	}
	return ""
}

// TextEntryFocused reports whether a text entry is focused (suppresses global
// hotkeys while typing in the query form or the save-path prompt).
func (c *Component) TextEntryFocused() bool {
	return c.Phase == PhaseQueryForm || c.Phase == PhaseSavePath
}

// UpdateForm handles a message for the query form (text-input routing).
func (c *Component) UpdateForm(msg tea.Msg) {
	// Form input is delegated from the shell to the query form text fields.
	// This is a simplified placeholder; the view owns direct rendering.
	_ = msg
}

// SetSize propagates container dimensions.
func (c *Component) SetSize(w, h int) {
	c.w, c.h = w, h
}

// HelpBindings returns the context-sensitive help bindings for the viewer.
func (c *Component) HelpBindings() []key.Binding {
	switch c.Phase {
	case PhaseQueryForm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "query")),
			// Scan moved to S (shift+s) so ctrl+s is the universal save hotkey.
			key.NewBinding(key.WithKeys("S"), key.WithHelp("shift+s", "scan")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	case PhaseScanWarning:
		return []key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y/enter", "confirm scan")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n/esc", "cancel")),
		}
	case PhaseResults:
		binds := []key.Binding{
			key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
			key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "item detail")),
			key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
			// Create rides the rebindable produce binding (default '+'); the
			// keys and help hint follow a config rebind, the verb stays
			// "create" (DynamoDB's produce is creating an item).
			key.NewBinding(
				key.WithKeys(c.Keys.Produce.Keys()...),
				key.WithHelp(c.Keys.Produce.Help().Key, "create"),
			),
			// U creates an item from a picked JSON file; the rebindable save
			// binding saves the selected item JSON to a file.
			key.NewBinding(key.WithKeys("U"), key.WithHelp("shift+u", "from file")),
			key.NewBinding(
				key.WithKeys(c.Keys.Save.Keys()...),
				key.WithHelp(c.Keys.Save.Help().Key, "save"),
			),
		}
		if c.HasMore {
			binds = append(binds, key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "more")))
		}
		binds = append(binds, key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back to form")))
		return binds
	case PhaseSavePath:
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhaseItemDetail:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		}
	case PhaseConfirmWrite:
		return []key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y/enter", "confirm")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n/esc", "cancel")),
		}
	default:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	}
}

// SurfaceHelpRows returns the documented keys for the DynamoDB viewer for
// the fullscreen help screen. Catalog-style: returns the full in-viewer key
// set across phases (query form and results) so the help screen documents
// the whole surface even when the viewer is not open.
func SurfaceHelpRows(km keys.Map) []keys.HelpRow {
	return []keys.HelpRow{
		{Key: "tab", Desc: "cycle query field", Note: "in the viewer"},
		{Key: "enter", Desc: "run query"},
		// Scan sits on the literal shift+s: ctrl+s (km.Save) is the universal
		// save-to-file hotkey, which in the results phase saves the selected item.
		{Key: "shift+s", Desc: "scan (cost-gated)"},
		{Key: "y", Desc: "item JSON detail"},
		keys.BindingHelpRow(km.Edit, "edit item in $EDITOR"),
		{Key: km.Produce.Help().Key, Desc: "create item"},
		{Key: km.Save.Help().Key, Desc: "save item JSON to a file"},
		{Key: "U", Desc: "create item from a file"},
	}
}

// rebuildColumns rebuilds AllColumns from the loaded items: PK/SK pinned first,
// then all other attribute names in alphabetical order.
func (c *Component) rebuildColumns(schema TableSchema) {
	seen := map[string]bool{}
	var extra []string
	for _, item := range c.Items {
		for k := range item.Attrs {
			if k != schema.PK && k != schema.SK && k != "" && !seen[k] {
				seen[k] = true
				extra = append(extra, k)
			}
		}
	}
	sort.Strings(extra)
	cols := []string{}
	if schema.PK != "" {
		cols = append(cols, schema.PK)
	}
	if schema.SK != "" {
		cols = append(cols, schema.SK)
	}
	cols = append(cols, extra...)
	c.AllColumns = cols
}

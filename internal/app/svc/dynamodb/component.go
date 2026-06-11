package dynamodb

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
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
type WriteSession struct {
	Active bool
	// Op is "edit" or "create".
	Op string
	// OriginalJSON is the item's JSON before editing (edit) or "" (create).
	OriginalJSON string
	// NewJSON is the validated new item JSON (set before confirm).
	NewJSON string
	// TempPath is the temp file being edited.
	TempPath string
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
		Keys:   o.Keys,
		Styles: o.Styles,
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

// RunQuery issues a DynamoDB Query with the current form values.
func (c *Component) RunQuery(h Host) tea.Cmd {
	schema := c.ActiveSchema()
	pkVal := strings.TrimSpace(c.QueryForm.PKValue)
	if pkVal == "" {
		c.QueryForm.Err = "partition key value is required"
		return nil
	}
	c.QueryForm.Err = ""
	c.Phase = PhaseResults
	c.Items = nil
	c.AllColumns = nil
	c.LastKey = nil
	c.HasMore = false
	c.SelectedIndex = 0
	c.QueryID++

	h.SetStatus("querying…")
	return tea.Batch(h.SetBusy(true), c.queryCmd(schema, pkVal, nil))
}

func (c *Component) queryCmd(schema TableSchema, pkVal string, startKey map[string]dbtypes.AttributeValue) tea.Cmd {
	gen := c.Gen
	qid := c.QueryID
	tableName := c.Session.TableName
	indexName := c.QueryForm.IndexName
	skOp := c.QueryForm.SKOp
	skVal := c.QueryForm.SKValue
	skVal2 := c.QueryForm.SKValue2
	client := c.Session.Client

	return func() tea.Msg {
		// Build the key condition expression.
		keyExpr := "#pk = :pk"
		exprAttrNames := map[string]string{"#pk": schema.PK}
		exprAttrVals := map[string]dbtypes.AttributeValue{
			":pk": stringOrNumberAttrVal(schema.PKType, pkVal),
		}
		if skOp != "" && schema.SK != "" {
			kce, names, vals := buildSKCondition(schema.SK, schema.SKType, skOp, skVal, skVal2)
			if kce != "" {
				keyExpr += " AND " + kce
				for k, v := range names {
					exprAttrNames[k] = v
				}
				for k, v := range vals {
					exprAttrVals[k] = v
				}
			}
		}
		input := &dynamodb.QueryInput{
			TableName:                 aws.String(tableName),
			KeyConditionExpression:    aws.String(keyExpr),
			ExpressionAttributeNames:  exprAttrNames,
			ExpressionAttributeValues: exprAttrVals,
		}
		if indexName != "" {
			input.IndexName = aws.String(indexName)
		}
		if startKey != nil {
			input.ExclusiveStartKey = startKey
		}
		out, err := client.Query(context.Background(), input)
		if err != nil {
			return QueryPageMsg{Gen: gen, QueryID: qid, Err: err}
		}
		var items []map[string]dbtypes.AttributeValue
		for _, item := range out.Items {
			items = append(items, item)
		}
		return QueryPageMsg{
			Gen:     gen,
			QueryID: qid,
			Items:   items,
			LastKey: out.LastEvaluatedKey,
		}
	}
}

// StartScan begins a DynamoDB Scan — shows the cost warning first.
func (c *Component) StartScan(h Host) tea.Cmd {
	c.Phase = PhaseScanWarning
	c.Items = nil
	c.AllColumns = nil
	c.LastKey = nil
	c.HasMore = false
	c.SelectedIndex = 0
	h.SetStatus("⚠ Scan reads the entire table — confirm to continue")
	return nil
}

// ConfirmScan proceeds after the operator acknowledged the scan cost warning.
func (c *Component) ConfirmScan(h Host) tea.Cmd {
	c.Phase = PhaseResults
	c.ScanID++
	h.SetStatus("scanning…")
	return tea.Batch(h.SetBusy(true), c.scanCmd(nil))
}

func (c *Component) scanCmd(startKey map[string]dbtypes.AttributeValue) tea.Cmd {
	gen := c.Gen
	sid := c.ScanID
	tableName := c.Session.TableName
	client := c.Session.Client
	return func() tea.Msg {
		input := &dynamodb.ScanInput{
			TableName: aws.String(tableName),
			Limit:     aws.Int32(100), // 1-page cap per design
		}
		if startKey != nil {
			input.ExclusiveStartKey = startKey
		}
		out, err := client.Scan(context.Background(), input)
		if err != nil {
			return ScanPageMsg{Gen: gen, ScanID: sid, Err: err}
		}
		var items []map[string]dbtypes.AttributeValue
		for _, item := range out.Items {
			items = append(items, item)
		}
		return ScanPageMsg{
			Gen:     gen,
			ScanID:  sid,
			Items:   items,
			LastKey: out.LastEvaluatedKey,
		}
	}
}

// HandleQueryPage handles a page of query results.
func (c *Component) HandleQueryPage(h Host, msg QueryPageMsg) tea.Cmd {
	if msg.Gen != c.Gen || msg.QueryID != c.QueryID {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		h.SetStatus("⚠ Query failed: " + msg.Err.Error())
		c.Phase = PhaseQueryForm
		return nil
	}
	schema := c.ActiveSchema()
	for _, raw := range msg.Items {
		row := buildItemRow(schema, raw)
		c.Items = append(c.Items, row)
	}
	c.rebuildColumns(schema)
	c.LastKey = msg.LastKey
	c.HasMore = len(msg.LastKey) > 0
	h.SetStatus(fmt.Sprintf("%d item(s)", len(c.Items)))
	return nil
}

// HandleScanPage handles a page of scan results.
func (c *Component) HandleScanPage(h Host, msg ScanPageMsg) tea.Cmd {
	if msg.Gen != c.Gen || msg.ScanID != c.ScanID {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		h.SetStatus("⚠ Scan failed: " + msg.Err.Error())
		c.Phase = PhaseQueryForm
		return nil
	}
	schema := c.ActiveSchema()
	for _, raw := range msg.Items {
		row := buildItemRow(schema, raw)
		c.Items = append(c.Items, row)
	}
	c.rebuildColumns(schema)
	c.LastKey = msg.LastKey
	c.HasMore = len(msg.LastKey) > 0
	h.SetStatus(fmt.Sprintf("%d item(s) scanned", len(c.Items)))
	return nil
}

// LoadMore loads the next page of results (query or scan).
func (c *Component) LoadMore(h Host) tea.Cmd {
	if !c.HasMore {
		return nil
	}
	schema := c.ActiveSchema()
	pkVal := strings.TrimSpace(c.QueryForm.PKValue)
	if pkVal != "" && c.Phase == PhaseResults {
		// Query more.
		c.QueryID++
		h.SetStatus("loading more…")
		return tea.Batch(h.SetBusy(true), c.queryCmd(schema, pkVal, c.LastKey))
	}
	// Scan more.
	c.ScanID++
	h.SetStatus("loading more…")
	return tea.Batch(h.SetBusy(true), c.scanCmd(c.LastKey))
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

// BeginEdit starts the edit-in-$EDITOR flow for the selected item.
func (c *Component) BeginEdit(h Host) tea.Cmd {
	if c.SelectedIndex < 0 || c.SelectedIndex >= len(c.Items) {
		return nil
	}
	item := c.Items[c.SelectedIndex]
	jsonBytes, err := attrsToJSON(item.Attrs)
	if err != nil {
		h.SetStatus("⚠ could not marshal item: " + err.Error())
		return nil
	}
	origJSON := string(jsonBytes)
	header := "# edit DynamoDB item — " + c.Session.TableName + "\n" +
		"# save & close to review diff; clear file to cancel\n"
	body := header + origJSON + "\n"
	path, err := editbuf.WriteTempFile("dynamo-edit", body)
	if err != nil {
		h.SetStatus("⚠ could not create temp file: " + err.Error())
		return nil
	}
	c.Write = WriteSession{
		Active:       true,
		Op:           "edit",
		OriginalJSON: origJSON,
		TempPath:     path,
	}
	c.Phase = PhaseEditing
	h.SetStatus("")
	return EditorCmd(path)
}

// BeginCreate starts the create-in-$EDITOR flow.
func (c *Component) BeginCreate(h Host) tea.Cmd {
	schema, _ := c.Session.SchemaCache[c.Session.TableName]
	skeleton := buildCreateSkeleton(schema)
	header := "# create DynamoDB item — " + c.Session.TableName + "\n" +
		"# fill in key attributes and any additional fields, then save & close\n"
	body := header + skeleton + "\n"
	path, err := editbuf.WriteTempFile("dynamo-create", body)
	if err != nil {
		h.SetStatus("⚠ could not create temp file: " + err.Error())
		return nil
	}
	c.Write = WriteSession{
		Active:       true,
		Op:           "create",
		OriginalJSON: "",
		TempPath:     path,
	}
	c.Phase = PhaseEditing
	h.SetStatus("")
	return EditorCmd(path)
}

// HandleEditorClosed processes the editor exit for an edit or create flow.
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	if !c.Write.Active || msg.Path != c.Write.TempPath {
		return nil // stale or unrelated close
	}
	if msg.Err != nil {
		h.SetStatus("⚠ editor failed: " + msg.Err.Error())
		c.cancelWrite(h)
		return nil
	}
	raw, err := os.ReadFile(msg.Path)
	if err != nil {
		h.SetStatus("⚠ could not read edited file: " + err.Error())
		c.cancelWrite(h)
		return nil
	}
	body := editbuf.StripErrorBlock(string(raw))
	body = stripCommentLines(body)
	if strings.TrimSpace(body) == "" {
		c.cancelWrite(h)
		h.SetStatus("cancelled (empty)")
		return nil
	}
	// Validate JSON.
	var itemMap map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &itemMap); err != nil {
		annotated := editbuf.AnnotateErrors(body, "item must be valid JSON: "+err.Error())
		_ = os.WriteFile(msg.Path, []byte(annotated), 0o600)
		h.SetStatus("invalid JSON — fix and save")
		return EditorCmd(msg.Path)
	}
	newJSON := strings.TrimSpace(body)
	c.Write.NewJSON = newJSON

	// Build diff for confirm phase.
	if c.Write.Op == "edit" {
		c.DiffBefore = c.Write.OriginalJSON
		c.DiffAfter = newJSON
	} else {
		c.DiffBefore = ""
		c.DiffAfter = newJSON
	}
	c.Phase = PhaseConfirmWrite
	return nil
}

// ConfirmWrite submits the PutItem after operator confirmation.
func (c *Component) ConfirmWrite(h Host) tea.Cmd {
	if !c.Write.Active {
		return nil
	}
	newJSON := c.Write.NewJSON
	tableName := c.Session.TableName
	client := c.Session.Client
	gen := c.Gen
	c.OpID++
	opid := c.OpID
	c.Phase = PhaseWriting
	h.SetStatus("writing item…")
	return tea.Batch(h.SetBusy(true), func() tea.Msg {
		item, err := jsonToAttrs(newJSON)
		if err != nil {
			return PutItemResultMsg{Gen: gen, OpID: opid, Err: fmt.Errorf("marshal: %w", err)}
		}
		_, apiErr := client.PutItem(context.Background(), &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item:      item,
		})
		return PutItemResultMsg{Gen: gen, OpID: opid, Err: apiErr}
	})
}

// HandlePutItemResult handles the PutItem response.
func (c *Component) HandlePutItemResult(h Host, msg PutItemResultMsg) tea.Cmd {
	if msg.Gen != c.Gen || msg.OpID != c.OpID {
		return nil
	}
	h.SetBusy(false)
	c.clearTempFile()
	c.Write = WriteSession{}
	if msg.Err != nil {
		h.SetStatus("⚠ PutItem failed: " + msg.Err.Error())
		c.Phase = PhaseResults
		return nil
	}
	h.SetStatus("item written — refreshing…")
	c.Phase = PhaseResults
	// Re-run the query/scan so the results reflect the write.
	return c.refresh(h)
}

// CancelWrite aborts the edit/create flow.
func (c *Component) CancelWrite(h Host) {
	c.cancelWrite(h)
	h.SetStatus("cancelled")
}

func (c *Component) cancelWrite(h Host) {
	c.clearTempFile()
	c.Write = WriteSession{}
	if c.Phase == PhaseEditing || c.Phase == PhaseConfirmWrite || c.Phase == PhaseWriting {
		c.Phase = PhaseResults
	}
}

func (c *Component) clearTempFile() {
	if c.Write.TempPath != "" {
		_ = os.Remove(c.Write.TempPath)
		c.Write.TempPath = ""
	}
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
// hotkeys while typing in the query form).
func (c *Component) TextEntryFocused() bool {
	return c.Phase == PhaseQueryForm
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
			key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "scan")),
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
			key.NewBinding(key.WithKeys("+"), key.WithHelp("+", "create")),
		}
		if c.HasMore {
			binds = append(binds, key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "more")))
		}
		binds = append(binds, key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back to form")))
		return binds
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

// refresh re-runs the last query or scan to pick up write changes.
func (c *Component) refresh(h Host) tea.Cmd {
	schema := c.ActiveSchema()
	pkVal := strings.TrimSpace(c.QueryForm.PKValue)
	if pkVal != "" {
		c.QueryID++
		c.Items = nil
		c.AllColumns = nil
		c.LastKey = nil
		return tea.Batch(h.SetBusy(true), c.queryCmd(schema, pkVal, nil))
	}
	// Was a scan — re-scan from start.
	c.ScanID++
	c.Items = nil
	c.AllColumns = nil
	c.LastKey = nil
	return tea.Batch(h.SetBusy(true), c.scanCmd(nil))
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

// ---- helpers ----

func buildItemRow(schema TableSchema, attrs map[string]dbtypes.AttributeValue) ItemRow {
	pkVal := ""
	if av, ok := attrs[schema.PK]; ok {
		pkVal = awsclient.AttributeValueToString(av)
	}
	skVal := ""
	if schema.SK != "" {
		if av, ok := attrs[schema.SK]; ok {
			skVal = awsclient.AttributeValueToString(av)
		}
	}
	attrJSON := attrsToJSONString(attrs)
	return ItemRow{
		PKValue:  pkVal,
		SKValue:  skVal,
		Attrs:    attrs,
		AttrJSON: attrJSON,
	}
}

func attrsToJSONString(attrs map[string]dbtypes.AttributeValue) string {
	m := make(map[string]any, len(attrs))
	for k, v := range attrs {
		m[k] = attrValueToAny(v)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return string(b)
}

func attrValueToAny(av dbtypes.AttributeValue) any {
	switch v := av.(type) {
	case *dbtypes.AttributeValueMemberS:
		return v.Value
	case *dbtypes.AttributeValueMemberN:
		return json.Number(v.Value)
	case *dbtypes.AttributeValueMemberBOOL:
		return v.Value
	case *dbtypes.AttributeValueMemberNULL:
		return nil
	case *dbtypes.AttributeValueMemberB:
		return v.Value
	case *dbtypes.AttributeValueMemberSS:
		return v.Value
	case *dbtypes.AttributeValueMemberNS:
		return v.Value
	case *dbtypes.AttributeValueMemberBS:
		return v.Value
	case *dbtypes.AttributeValueMemberL:
		out := make([]any, len(v.Value))
		for i, elem := range v.Value {
			out[i] = attrValueToAny(elem)
		}
		return out
	case *dbtypes.AttributeValueMemberM:
		out := make(map[string]any, len(v.Value))
		for k, elem := range v.Value {
			out[k] = attrValueToAny(elem)
		}
		return out
	}
	return nil
}

func attrsToJSON(attrs map[string]dbtypes.AttributeValue) ([]byte, error) {
	m := make(map[string]any, len(attrs))
	for k, v := range attrs {
		m[k] = attrValueToAny(v)
	}
	return json.MarshalIndent(m, "", "  ")
}

func jsonToAttrs(jsonStr string) (map[string]dbtypes.AttributeValue, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(jsonStr), &m); err != nil {
		return nil, err
	}
	attrs := make(map[string]dbtypes.AttributeValue, len(m))
	for k, v := range m {
		attrs[k] = anyToAttrValue(v)
	}
	return attrs, nil
}

func anyToAttrValue(v any) dbtypes.AttributeValue {
	if v == nil {
		return &dbtypes.AttributeValueMemberNULL{Value: true}
	}
	switch val := v.(type) {
	case string:
		return &dbtypes.AttributeValueMemberS{Value: val}
	case float64:
		return &dbtypes.AttributeValueMemberN{Value: fmt.Sprintf("%g", val)}
	case json.Number:
		return &dbtypes.AttributeValueMemberN{Value: val.String()}
	case bool:
		return &dbtypes.AttributeValueMemberBOOL{Value: val}
	case map[string]any:
		attrs := make(map[string]dbtypes.AttributeValue, len(val))
		for k, elem := range val {
			attrs[k] = anyToAttrValue(elem)
		}
		return &dbtypes.AttributeValueMemberM{Value: attrs}
	case []any:
		elems := make([]dbtypes.AttributeValue, len(val))
		for i, elem := range val {
			elems[i] = anyToAttrValue(elem)
		}
		return &dbtypes.AttributeValueMemberL{Value: elems}
	}
	return &dbtypes.AttributeValueMemberS{Value: fmt.Sprintf("%v", v)}
}

func stringOrNumberAttrVal(attrType, value string) dbtypes.AttributeValue {
	if attrType == "N" {
		return &dbtypes.AttributeValueMemberN{Value: value}
	}
	return &dbtypes.AttributeValueMemberS{Value: value}
}

func buildSKCondition(
	skName, skType, op, val1, val2 string,
) (string, map[string]string, map[string]dbtypes.AttributeValue) {
	names := map[string]string{"#sk": skName}
	vals := map[string]dbtypes.AttributeValue{}
	switch op {
	case "=":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk = :skv", names, vals
	case "begins_with":
		vals[":skv"] = &dbtypes.AttributeValueMemberS{Value: val1}
		return "begins_with(#sk, :skv)", names, vals
	case "between":
		vals[":skv1"] = stringOrNumberAttrVal(skType, val1)
		vals[":skv2"] = stringOrNumberAttrVal(skType, val2)
		return "#sk BETWEEN :skv1 AND :skv2", names, vals
	case "<":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk < :skv", names, vals
	case ">":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk > :skv", names, vals
	case "<=":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk <= :skv", names, vals
	case ">=":
		vals[":skv"] = stringOrNumberAttrVal(skType, val1)
		return "#sk >= :skv", names, vals
	}
	return "", nil, nil
}

func buildCreateSkeleton(schema TableSchema) string {
	m := map[string]any{}
	switch schema.PKType {
	case "N":
		m[schema.PK] = 0
	default:
		m[schema.PK] = ""
	}
	if schema.SK != "" {
		switch schema.SKType {
		case "N":
			m[schema.SK] = 0
		default:
			m[schema.SK] = ""
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return string(b)
}

// parseTableSchema extracts the key schema from a DescribeTable response.
func parseTableSchema(out *dynamodb.DescribeTableOutput) TableSchema {
	if out == nil || out.Table == nil {
		return TableSchema{}
	}
	tbl := out.Table
	schema := TableSchema{}

	// Build attribute type map.
	attrTypes := map[string]string{}
	for _, ad := range tbl.AttributeDefinitions {
		if ad.AttributeName != nil {
			attrTypes[*ad.AttributeName] = string(ad.AttributeType)
		}
	}

	// Base table key schema.
	for _, ks := range tbl.KeySchema {
		if ks.AttributeName == nil {
			continue
		}
		switch ks.KeyType {
		case dbtypes.KeyTypeHash:
			schema.PK = *ks.AttributeName
			schema.PKType = attrTypes[*ks.AttributeName]
		case dbtypes.KeyTypeRange:
			schema.SK = *ks.AttributeName
			schema.SKType = attrTypes[*ks.AttributeName]
		}
	}

	// GSIs.
	for _, gsi := range tbl.GlobalSecondaryIndexes {
		if gsi.IndexName == nil {
			continue
		}
		g := GSISchema{Name: *gsi.IndexName}
		for _, ks := range gsi.KeySchema {
			if ks.AttributeName == nil {
				continue
			}
			switch ks.KeyType {
			case dbtypes.KeyTypeHash:
				g.PK = *ks.AttributeName
				g.PKType = attrTypes[*ks.AttributeName]
			case dbtypes.KeyTypeRange:
				g.SK = *ks.AttributeName
				g.SKType = attrTypes[*ks.AttributeName]
			}
		}
		schema.GSIs = append(schema.GSIs, g)
	}
	return schema
}

// stripCommentLines removes lines starting with '#' (editor header comments).
func stripCommentLines(s string) string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

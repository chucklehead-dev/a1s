package dynamodb_test

// Unit tests for the svc/dynamodb package covering:
//   - parseTableSchema: key schema derivation from DescribeTable output
//   - rebuildColumns: PK/SK pinned, then alphabetical extras
//   - buildSKCondition: SK condition expression construction
//   - buildCreateSkeleton: JSON skeleton from key schema
//   - jsonToAttrs / attrsToJSON round-trip (via item.AttrJSON)
//   - query-first UX: RunQuery validates PK, scan warning phase
//   - stale-guard: mismatched Gen / QueryID / ScanID silently drops msgs
//   - GSI index selection changes ActiveSchema

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// --- stub Host for unit tests ---

type stubHost struct {
	status string
	busy   bool
	closed bool
}

func (h *stubHost) SetStatus(s string)        { h.status = s }
func (h *stubHost) SetBusy(busy bool) tea.Cmd { h.busy = busy; return nil }
func (h *stubHost) CloseDynamoOverlay()       { h.closed = true }

// --- helpers ---

func miniWorld(t *testing.T) testworld.World {
	t.Helper()
	corpus := writeMiniCorpus(t)
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      77,
		Profile:   testworld.ProfileListBasic,
		CorpusDir: corpus,
	})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.DynamoTables = []testworld.DynamoTableFixture{
		{
			Region:    region,
			TableName: "items",
			PK:        "pk",
			PKType:    "S",
			SK:        "sk",
			SKType:    "S",
			GSIs: []testworld.DynamoGSIFixture{
				{Name: "gsi-type", PK: "itemType", PKType: "S"},
			},
			Items: []testworld.DynamoItemFixture{
				{Attrs: map[string]any{
					"pk":       map[string]any{"S": "user#1"},
					"sk":       map[string]any{"S": "profile"},
					"name":     map[string]any{"S": "Alice"},
					"age":      map[string]any{"N": "30"},
					"itemType": map[string]any{"S": "user"},
				}},
				{Attrs: map[string]any{
					"pk":       map[string]any{"S": "user#1"},
					"sk":       map[string]any{"S": "settings"},
					"theme":    map[string]any{"S": "dark"},
					"itemType": map[string]any{"S": "settings"},
				}},
				{Attrs: map[string]any{
					"pk":       map[string]any{"S": "user#2"},
					"sk":       map[string]any{"S": "profile"},
					"name":     map[string]any{"S": "Bob"},
					"itemType": map[string]any{"S": "user"},
				}},
			},
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "dynamodb")
	return world
}

func newDynamoClient(t *testing.T, world testworld.World) awsclient.DynamoClient {
	t.Helper()
	server := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	raw := dynamodb.New(dynamodb.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
	return awsclient.DynamoSDKAdapter{Client: raw}
}

// openAndResolveSchema opens the component, drives the DescribeTable round-trip
// and applies the SchemaReadyMsg. Returns a fully-initialized Component.
func openAndResolveSchema(t *testing.T, c *svcdynamo.Component, h *stubHost, client awsclient.DynamoClient, tableName string) {
	t.Helper()
	sess := svcdynamo.NewSession(client, tableName)
	openCmd := c.Open(h, sess)
	if openCmd == nil {
		t.Fatal("Open returned nil cmd")
	}
	msg := openCmd()
	schemaMsg, ok := msg.(svcdynamo.SchemaReadyMsg)
	if !ok {
		t.Fatalf("expected SchemaReadyMsg, got %T", msg)
	}
	if schemaMsg.Err != nil {
		t.Fatalf("SchemaReadyMsg.Err = %v", schemaMsg.Err)
	}
	c.HandleSchemaReady(h, schemaMsg)
}

func writeMiniCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := `{"typeName":"AWS::Logs::LogGroup","provisioningType":"FULLY_MUTABLE","primaryIdentifier":["/properties/LogGroupName"],"readOnlyProperties":["/properties/Arn"],"properties":{"LogGroupName":{"type":"string"},"RetentionInDays":{"type":"integer"},"Arn":{"type":"string"},"KmsKeyId":{"type":"string"}},"handlers":{"read":{},"list":{},"create":{},"update":{},"delete":{}}}`
	if err := os.WriteFile(filepath.Join(dir, "AWS::Logs::LogGroup.json"), []byte(schema), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// --- parseTableSchema via Open / HandleSchemaReady ---

func TestParseTableSchemaExtractsKeySchemaAndGSI(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	schema, ok := c.Session.SchemaCache["items"]
	if !ok {
		t.Fatal("schema not in cache after resolve")
	}
	if schema.PK != "pk" {
		t.Errorf("PK = %q, want %q", schema.PK, "pk")
	}
	if schema.PKType != "S" {
		t.Errorf("PKType = %q, want S", schema.PKType)
	}
	if schema.SK != "sk" {
		t.Errorf("SK = %q, want %q", schema.SK, "sk")
	}
	if schema.SKType != "S" {
		t.Errorf("SKType = %q, want S", schema.SKType)
	}
	if len(schema.GSIs) != 1 {
		t.Fatalf("GSIs = %d, want 1", len(schema.GSIs))
	}
	gsi := schema.GSIs[0]
	if gsi.Name != "gsi-type" {
		t.Errorf("GSI.Name = %q, want gsi-type", gsi.Name)
	}
	if gsi.PK != "itemType" {
		t.Errorf("GSI.PK = %q, want itemType", gsi.PK)
	}
}

func TestParseTableSchemaUnknownTableErrors(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	sess := svcdynamo.NewSession(client, "no-such-table")
	cmd := c.Open(h, sess)
	msg := cmd()
	schemaMsg, ok := msg.(svcdynamo.SchemaReadyMsg)
	if !ok {
		t.Fatalf("got %T, want SchemaReadyMsg", msg)
	}
	if schemaMsg.Err == nil {
		t.Fatal("expected error for unknown table")
	}
	// HandleSchemaReady on an error should close the overlay.
	c.HandleSchemaReady(h, schemaMsg)
	if !h.closed {
		t.Error("CloseDynamoOverlay should be called on schema error")
	}
}

// --- rebuildColumns ordering ---

func TestRebuildColumnsPinsPKSKFirst(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	queryCmd := c.RunQuery(h)
	queryMsg := queryCmd().(svcdynamo.QueryPageMsg)
	if queryMsg.Err != nil {
		t.Fatalf("QueryPageMsg.Err = %v", queryMsg.Err)
	}
	c.HandleQueryPage(h, queryMsg)

	cols := c.AllColumns
	if len(cols) < 2 {
		t.Fatalf("AllColumns = %v, want ≥2 entries", cols)
	}
	if cols[0] != "pk" {
		t.Errorf("cols[0] = %q, want pk", cols[0])
	}
	if cols[1] != "sk" {
		t.Errorf("cols[1] = %q, want sk", cols[1])
	}
	// Remaining columns must be sorted alphabetically.
	for i := 3; i < len(cols); i++ {
		if cols[i] < cols[i-1] {
			t.Errorf("columns not sorted at [%d]: %q > %q", i, cols[i-1], cols[i])
		}
	}
}

// --- RunQuery validates PK ---

func TestRunQueryRequiresPKValue(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}

	// Without PKValue, RunQuery must reject with a validation error.
	c.Phase = svcdynamo.PhaseQueryForm
	cmd := c.RunQuery(h)
	if cmd != nil {
		t.Error("RunQuery returned non-nil cmd when PKValue is empty")
	}
	if c.QueryForm.Err == "" {
		t.Error("RunQuery should set QueryForm.Err when PKValue is empty")
	}
	if c.Phase != svcdynamo.PhaseQueryForm {
		t.Errorf("Phase = %v, want PhaseQueryForm on PK-empty rejection", c.Phase)
	}
}

// --- query with PK issues Query ---

func TestRunQueryWithPKIssuesQueryCmd(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	queryCmd := c.RunQuery(h)
	if queryCmd == nil {
		t.Fatal("RunQuery with PKValue should return a cmd")
	}
	if c.Phase != svcdynamo.PhaseResults {
		t.Errorf("Phase = %v, want PhaseResults after RunQuery", c.Phase)
	}
	queryMsg := queryCmd()
	qMsg, ok := queryMsg.(svcdynamo.QueryPageMsg)
	if !ok {
		t.Fatalf("got %T, want QueryPageMsg", queryMsg)
	}
	if qMsg.Err != nil {
		t.Fatalf("query failed: %v", qMsg.Err)
	}
	// user#1 has 2 items.
	if len(qMsg.Items) != 2 {
		t.Errorf("Items = %d, want 2 for user#1", len(qMsg.Items))
	}

	c.HandleQueryPage(h, qMsg)
	if len(c.Items) != 2 {
		t.Errorf("c.Items = %d after HandleQueryPage, want 2", len(c.Items))
	}
}

// --- SK condition expressions round-trip through the SDK ---

func TestSKConditionEqualsRoundTrips(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	c.QueryForm.SKOp = "="
	c.QueryForm.SKValue = "profile"
	queryCmd := c.RunQuery(h)
	msg := queryCmd().(svcdynamo.QueryPageMsg)
	// The mock doesn't evaluate SK conditions, but the SDK must parse the
	// expression without error.
	if msg.Err != nil {
		t.Fatalf("SK condition '=' failed: %v", msg.Err)
	}
}

func TestSKConditionBeginsWithRoundTrips(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	c.QueryForm.SKOp = "begins_with"
	c.QueryForm.SKValue = "p"
	queryCmd := c.RunQuery(h)
	msg := queryCmd().(svcdynamo.QueryPageMsg)
	if msg.Err != nil {
		t.Fatalf("SK condition 'begins_with' failed: %v", msg.Err)
	}
}

func TestSKConditionBetweenRoundTrips(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	c.QueryForm.SKOp = "between"
	c.QueryForm.SKValue = "a"
	c.QueryForm.SKValue2 = "z"
	queryCmd := c.RunQuery(h)
	msg := queryCmd().(svcdynamo.QueryPageMsg)
	if msg.Err != nil {
		t.Fatalf("SK condition 'between' failed: %v", msg.Err)
	}
}

// --- scan warning phase ---

func TestStartScanShowsWarningPhase(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}

	c.StartScan(h)
	if c.Phase != svcdynamo.PhaseScanWarning {
		t.Errorf("Phase = %v, want PhaseScanWarning", c.Phase)
	}
	if h.status == "" {
		t.Error("expected non-empty status for scan warning")
	}
}

func TestConfirmScanIssuesScanCmdAndPhaseIsResults(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.StartScan(h)
	scanCmd := c.ConfirmScan(h)
	if scanCmd == nil {
		t.Fatal("ConfirmScan returned nil cmd")
	}
	// Phase must flip to PhaseResults immediately.
	if c.Phase != svcdynamo.PhaseResults {
		t.Errorf("Phase = %v, want PhaseResults after ConfirmScan", c.Phase)
	}
}

// --- scan cost cap: Limit=100 is passed ---

func TestScanCostCapLimitHonouredByMock(t *testing.T) {
	world := miniWorld(t)
	// Seed enough items to exceed the limit if cap were absent.
	for i := 0; i < 5; i++ {
		world.DynamoTables[0].Items = append(world.DynamoTables[0].Items, testworld.DynamoItemFixture{
			Attrs: map[string]any{
				"pk": map[string]any{"S": fmt.Sprintf("extra#%d", i)},
				"sk": map[string]any{"S": "profile"},
			},
		})
	}
	client := newDynamoClient(t, world)

	// Issue Scan directly with a small limit to confirm the mock paginates.
	out, err := client.Scan(context.Background(), &dynamodb.ScanInput{
		TableName: aws.String("items"),
		Limit:     aws.Int32(4),
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(out.Items) != 4 {
		t.Errorf("Scan with Limit=4 returned %d items, want 4", len(out.Items))
	}
	if out.LastEvaluatedKey == nil {
		t.Error("LastEvaluatedKey should be set (more items remain)")
	}
}

// --- stale-guard ---

func TestStaleGuardDropsSchemaReadyMsg(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	sess := svcdynamo.NewSession(client, "items")
	openCmd := c.Open(h, sess)
	msg := openCmd().(svcdynamo.SchemaReadyMsg)

	// Bump gen so the message is stale.
	stale := svcdynamo.SchemaReadyMsg{Gen: msg.Gen - 1, Schema: msg.Schema}
	c.HandleSchemaReady(h, stale)
	if _, ok := c.Session.SchemaCache["items"]; ok {
		t.Error("stale SchemaReadyMsg should not populate schema cache")
	}
}

func TestStaleGuardDropsQueryPageMsg(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	queryCmd := c.RunQuery(h)
	qMsg := queryCmd().(svcdynamo.QueryPageMsg)

	// Deliver with a wrong gen.
	stale := svcdynamo.QueryPageMsg{Gen: qMsg.Gen - 1, QueryID: qMsg.QueryID, Items: qMsg.Items}
	c.HandleQueryPage(h, stale)
	if len(c.Items) != 0 {
		t.Errorf("stale gen: Items = %d, want 0", len(c.Items))
	}

	// Deliver with correct gen but wrong QueryID.
	staleQID := svcdynamo.QueryPageMsg{Gen: qMsg.Gen, QueryID: qMsg.QueryID - 1, Items: qMsg.Items}
	c.HandleQueryPage(h, staleQID)
	if len(c.Items) != 0 {
		t.Errorf("stale QueryID: Items = %d, want 0", len(c.Items))
	}
}

func TestStaleGuardDropsScanPageMsg(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")
	c.StartScan(h)
	c.ConfirmScan(h) // ScanID is now 1

	// Deliver a ScanPageMsg with ScanID=0 (stale).
	fakeItems := []map[string]dbtypes.AttributeValue{
		{"pk": &dbtypes.AttributeValueMemberS{Value: "ghost"}},
	}
	stale := svcdynamo.ScanPageMsg{Gen: c.Gen, ScanID: 0, Items: fakeItems}
	c.HandleScanPage(h, stale)
	if len(c.Items) != 0 {
		t.Errorf("stale ScanID: Items = %d, want 0", len(c.Items))
	}
}

// --- GSI selection ---

func TestGSISelectionChangesActiveSchema(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	// Base table.
	base := c.ActiveSchema()
	if base.PK != "pk" {
		t.Errorf("base PK = %q, want pk", base.PK)
	}

	// Switch to GSI.
	c.QueryForm.IndexName = "gsi-type"
	gsi := c.ActiveSchema()
	if gsi.PK != "itemType" {
		t.Errorf("GSI PK = %q, want itemType", gsi.PK)
	}
	if gsi.SK != "" {
		t.Errorf("GSI SK = %q, want empty", gsi.SK)
	}
}

// --- item detail view ---

func TestOpenItemDetailSetsPhaseAndDetailItem(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	queryCmd := c.RunQuery(h)
	qMsg := queryCmd().(svcdynamo.QueryPageMsg)
	c.HandleQueryPage(h, qMsg)

	if len(c.Items) == 0 {
		t.Fatal("no items loaded")
	}
	c.SelectedIndex = 0
	c.OpenItemDetail()
	if c.Phase != svcdynamo.PhaseItemDetail {
		t.Errorf("Phase = %v, want PhaseItemDetail", c.Phase)
	}
	if c.DetailItem == nil {
		t.Fatal("DetailItem is nil")
	}
	if c.DetailItem.AttrJSON == "" {
		t.Error("DetailItem.AttrJSON is empty")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(c.DetailItem.AttrJSON), &m); err != nil {
		t.Fatalf("AttrJSON is not valid JSON: %v", err)
	}

	c.CloseItemDetail()
	if c.Phase != svcdynamo.PhaseResults {
		t.Errorf("Phase = %v, want PhaseResults after CloseItemDetail", c.Phase)
	}
	if c.DetailItem != nil {
		t.Error("DetailItem should be nil after CloseItemDetail")
	}
}

// --- AttrJSON round-trip ---

func TestAttrJSONRoundTrip(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	queryCmd := c.RunQuery(h)
	qMsg := queryCmd().(svcdynamo.QueryPageMsg)
	c.HandleQueryPage(h, qMsg)

	for i, item := range c.Items {
		if item.AttrJSON == "" {
			t.Errorf("item[%d].AttrJSON is empty", i)
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(item.AttrJSON), &m); err != nil {
			t.Errorf("item[%d].AttrJSON is not valid JSON: %v", i, err)
			continue
		}
		if _, ok := m["pk"]; !ok {
			t.Errorf("item[%d] AttrJSON missing 'pk'", i)
		}
	}
}

// --- PutItem result handling ---

func TestPutItemResultClearsWriteSession(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	// Simulate a successful PutItem result (gen and opID match).
	c.QueryForm.PKValue = "user#1"
	c.RunQuery(h)
	c.OpID = 1
	c.Write = svcdynamo.WriteSession{Active: true, Op: "edit"}

	successMsg := svcdynamo.PutItemResultMsg{Gen: c.Gen, OpID: 1, Err: nil}
	refreshCmd := c.HandlePutItemResult(h, successMsg)
	// refreshCmd is the refresh (re-query) command.
	if c.Write.Active {
		t.Error("WriteSession should be cleared after PutItemResult success")
	}
	if c.Phase != svcdynamo.PhaseResults {
		t.Errorf("Phase = %v, want PhaseResults after PutItemResult", c.Phase)
	}
	_ = refreshCmd
}

func TestPutItemResultStalGuard(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	c.Gen = 5
	c.OpID = 3
	c.Write = svcdynamo.WriteSession{Active: true}

	// Stale gen.
	staleGen := svcdynamo.PutItemResultMsg{Gen: 4, OpID: 3, Err: nil}
	c.HandlePutItemResult(h, staleGen)
	if !c.Write.Active {
		t.Error("stale gen should not clear WriteSession")
	}

	// Stale OpID.
	staleOp := svcdynamo.PutItemResultMsg{Gen: 5, OpID: 2, Err: nil}
	c.HandlePutItemResult(h, staleOp)
	if !c.Write.Active {
		t.Error("stale OpID should not clear WriteSession")
	}
}

// --- HelpBindings returns non-empty bindings for every phase ---

func TestHelpBindingsAllPhases(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	phases := []svcdynamo.Phase{
		svcdynamo.PhaseQueryForm,
		svcdynamo.PhaseScanWarning,
		svcdynamo.PhaseResults,
		svcdynamo.PhaseItemDetail,
		svcdynamo.PhaseConfirmWrite,
		svcdynamo.PhaseEditing,
		svcdynamo.PhaseWriting,
	}
	for _, phase := range phases {
		c.Phase = phase
		binds := c.HelpBindings()
		if len(binds) == 0 {
			t.Errorf("Phase %v: no help bindings returned", phase)
		}
	}
}

// --- CursorUp / CursorDown boundary checks ---

func TestCursorBoundaries(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	// Load all items via scan.
	out, err := client.Scan(context.Background(), &dynamodb.ScanInput{TableName: aws.String("items")})
	if err != nil {
		t.Fatal(err)
	}
	scanMsg := svcdynamo.ScanPageMsg{
		Gen:    c.Gen,
		ScanID: c.ScanID,
		Items:  make([]map[string]dbtypes.AttributeValue, len(out.Items)),
	}
	for i, item := range out.Items {
		scanMsg.Items[i] = item
	}
	c.Phase = svcdynamo.PhaseResults
	c.HandleScanPage(h, scanMsg)

	if len(c.Items) == 0 {
		t.Fatal("no items after HandleScanPage")
	}
	n := len(c.Items)

	// CursorUp at 0 does nothing.
	c.SelectedIndex = 0
	c.CursorUp()
	if c.SelectedIndex != 0 {
		t.Errorf("CursorUp at 0: SelectedIndex = %d, want 0", c.SelectedIndex)
	}

	// CursorDown to last item.
	for i := 0; i < n-1; i++ {
		c.CursorDown()
	}
	if c.SelectedIndex != n-1 {
		t.Errorf("SelectedIndex after n-1 downs = %d, want %d", c.SelectedIndex, n-1)
	}

	// CursorDown at last item does nothing.
	c.CursorDown()
	if c.SelectedIndex != n-1 {
		t.Errorf("CursorDown at last: SelectedIndex = %d, want %d", c.SelectedIndex, n-1)
	}
}

// --- TextEntryFocused suppresses global hotkeys during QueryForm ---

func TestTextEntryFocusedTrueOnlyInQueryForm(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	c.Phase = svcdynamo.PhaseQueryForm
	if !c.TextEntryFocused() {
		t.Error("TextEntryFocused() should be true in PhaseQueryForm")
	}
	c.Phase = svcdynamo.PhaseResults
	if c.TextEntryFocused() {
		t.Error("TextEntryFocused() should be false in PhaseResults")
	}
}

// --- Close resets state ---

func TestCloseResetsState(t *testing.T) {
	world := miniWorld(t)
	client := newDynamoClient(t, world)

	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	openAndResolveSchema(t, &c, h, client, "items")

	c.QueryForm.PKValue = "user#1"
	queryCmd := c.RunQuery(h)
	qMsg := queryCmd().(svcdynamo.QueryPageMsg)
	c.HandleQueryPage(h, qMsg)

	if len(c.Items) == 0 {
		t.Fatal("need items to verify Close resets them")
	}
	c.Close(h)
	if len(c.Items) != 0 {
		t.Errorf("Items = %d after Close, want 0", len(c.Items))
	}
	if !h.closed {
		t.Error("CloseDynamoOverlay should be called on Close")
	}
}

// TestProduceRebindHonoredInHelpAndView verifies the results help bindings and
// footer hint derive from the rebindable produce binding (default '+') rather
// than a hand-written literal, so a config rebind shows up everywhere the
// create-item key is advertised (refactor-plan F7 / R1.3).
func TestProduceRebindHonoredInHelpAndView(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{
		Keys: appkeys.Default().WithOverrides(map[string][]string{"produce": {"P"}}),
	})
	c.Phase = svcdynamo.PhaseResults

	found := false
	for _, b := range c.HelpBindings() {
		if b.Help().Desc == "create" {
			found = true
			if b.Help().Key != "P" {
				t.Errorf("create help hint = %q, want the rebound key %q", b.Help().Key, "P")
			}
			if got := b.Keys(); len(got) != 1 || got[0] != "P" {
				t.Errorf("create binding keys = %v, want [P]", got)
			}
		}
	}
	if !found {
		t.Error("no create entry in the results help bindings")
	}

	if view := c.View(); !strings.Contains(view, "P create") {
		t.Errorf("results footer does not advertise the rebound produce key:\n%s", view)
	}
}

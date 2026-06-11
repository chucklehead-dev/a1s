package dynamodb

// flow_query.go — query and scan flow methods.
// Split from component.go to keep file length within the 500-line revive limit.

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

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

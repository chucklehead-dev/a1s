package testworld

// DynamoDB mock operations: DescribeTable, Query, Scan, PutItem, DeleteItem,
// GetItem. DynamoDB speaks awsJson1.0 with X-Amz-Target routing
// (DynamoDB_20120810.<Operation>). Request and response keys are derived from
// the generated aws-sdk-go-v2 types; every modeled operation is round-tripped
// through the real SDK client in mock_dynamodb_test.go (Smithy fidelity gate).
//
// DynamoDB AttributeValues use the DynamoDB JSON wire format:
//   {"S": "string"}, {"N": "42"}, {"BOOL": true}, {"NULL": true},
//   {"B": "<base64>"}, {"L": [...]}, {"M": {...}}, etc.
// Items in DynamoItemFixture.Attrs store these wire-format objects as map[string]any.
// The mock marshals them back to the wire map directly without re-encoding through
// the SDK types, which would require AttributeValue deserialization outside the SDK.
//
// Documented divergence: AttributeValue wire format is documented in
// https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Programming.LowLevelAPI.html
// The mock uses the raw map representation to avoid double-encoding.

import (
	"encoding/json"
	"net/http"
	"strings"
)

// --- DescribeTable ---

func (s *MockServer) dynamoDescribeTable(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	tableName := valueString(params, "TableName")
	if errFixture, ok := s.mockError("dynamodb", "DescribeTable", dynamoScopeID(region), region, tableName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	table := s.findDynamoTable(world, region, tableName)
	if table == nil {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException", "Requested resource not found: Table: "+tableName+" not found")
		return http.StatusBadRequest, "dynamodb table not found: " + tableName
	}
	resp := buildDescribeTableResponse(table)
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// buildDescribeTableResponse constructs the DescribeTable wire response.
// Keys mirror dynamodb/types.TableDescription and related types; derived from
// the generated SDK types (Smithy fidelity gate: mock_dynamodb_test.go).
func buildDescribeTableResponse(table *DynamoTableFixture) map[string]any {
	// AttributeDefinitions: one entry per unique attribute in key schemas.
	attrDefs := buildAttrDefs(table)

	// Base table KeySchema.
	keySchema := buildKeySchema(table.PK, table.SK)

	// GSIs.
	var gsis []map[string]any
	for _, gsi := range table.GSIs {
		gsiKeySchema := buildKeySchema(gsi.PK, gsi.SK)
		gsiAttrDefs := buildGSIAttrDefs(gsi)
		// Merge gsiAttrDefs into attrDefs (dedup by name).
		for _, ad := range gsiAttrDefs {
			name := ad["AttributeName"].(string)
			found := false
			for _, existing := range attrDefs {
				if existing["AttributeName"].(string) == name {
					found = true
					break
				}
			}
			if !found {
				attrDefs = append(attrDefs, ad)
			}
		}
		gsis = append(gsis, map[string]any{
			"IndexName":   gsi.Name,
			"KeySchema":   gsiKeySchema,
			"Projection":  map[string]any{"ProjectionType": "ALL"},
			"IndexStatus": "ACTIVE",
		})
	}

	tableDesc := map[string]any{
		"TableName":            table.TableName,
		"TableStatus":          "ACTIVE",
		"AttributeDefinitions": attrDefs,
		"KeySchema":            keySchema,
		"ItemCount":            len(table.Items),
		"TableSizeBytes":       0,
		"ProvisionedThroughput": map[string]any{
			"ReadCapacityUnits":  5,
			"WriteCapacityUnits": 5,
		},
	}
	if len(gsis) > 0 {
		tableDesc["GlobalSecondaryIndexes"] = gsis
	}
	return map[string]any{"Table": tableDesc}
}

func buildAttrDefs(table *DynamoTableFixture) []map[string]any {
	defs := []map[string]any{
		{"AttributeName": table.PK, "AttributeType": table.PKType},
	}
	if table.SK != "" && table.SKType != "" {
		defs = append(defs, map[string]any{"AttributeName": table.SK, "AttributeType": table.SKType})
	}
	return defs
}

func buildGSIAttrDefs(gsi DynamoGSIFixture) []map[string]any {
	defs := []map[string]any{
		{"AttributeName": gsi.PK, "AttributeType": gsi.PKType},
	}
	if gsi.SK != "" && gsi.SKType != "" {
		defs = append(defs, map[string]any{"AttributeName": gsi.SK, "AttributeType": gsi.SKType})
	}
	return defs
}

func buildKeySchema(pk, sk string) []map[string]any {
	ks := []map[string]any{{"AttributeName": pk, "KeyType": "HASH"}}
	if sk != "" {
		ks = append(ks, map[string]any{"AttributeName": sk, "KeyType": "RANGE"})
	}
	return ks
}

// --- Query ---

func (s *MockServer) dynamoQuery(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	tableName := valueString(params, "TableName")
	if errFixture, ok := s.mockError("dynamodb", "Query", dynamoScopeID(region), region, tableName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	table := s.findDynamoTable(world, region, tableName)
	if table == nil {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException", "Requested resource not found")
		return http.StatusBadRequest, "dynamodb table not found: " + tableName
	}

	// Resolve the effective key schema from IndexName (base or GSI).
	indexName := valueString(params, "IndexName")
	pkAttr, _ := resolveIndexSchema(table, indexName)

	// Parse KeyConditionExpression to extract the PK value being queried.
	// The mock implements a conservative subset: it matches items whose PK
	// attribute value equals the queried value (case-sensitive string/number
	// equality). Complex SK conditions are not evaluated — the mock returns
	// all items matching the PK partition, covering the integration test's
	// correctness needs without reimplementing the full condition evaluator.
	pkVal := extractPKValueFromExpr(params)

	// Collect matching items (hold mu for copy-on-write safety).
	s.mu.Lock()
	snapshot := snapshotTable(table)
	s.mu.Unlock()

	var matched []map[string]any
	for _, item := range snapshot {
		if attrEquals(item[pkAttr], pkVal) {
			matched = append(matched, item)
		}
	}

	// Pagination via ExclusiveStartKey.
	pageSize := dynamoPageSize(params)
	startIdx := 0
	if esk, ok := params["ExclusiveStartKey"]; ok && esk != nil {
		startIdx = parseDynamoPageTokenAny(esk, len(matched))
	}
	end := startIdx + pageSize
	var lastKey any
	if end < len(matched) {
		lastKey = encodeDynamoPageToken(end)
	} else {
		end = len(matched)
	}

	page := matched[startIdx:end]
	resp := map[string]any{
		"Count":        len(page),
		"ScannedCount": len(page),
		"Items":        page,
	}
	if lastKey != nil {
		resp["LastEvaluatedKey"] = lastKey
	}
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// --- Scan ---

func (s *MockServer) dynamoScan(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	tableName := valueString(params, "TableName")
	if errFixture, ok := s.mockError("dynamodb", "Scan", dynamoScopeID(region), region, tableName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	table := s.findDynamoTable(world, region, tableName)
	if table == nil {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException", "Requested resource not found")
		return http.StatusBadRequest, "dynamodb table not found: " + tableName
	}

	s.mu.Lock()
	snapshot := snapshotTable(table)
	s.mu.Unlock()

	pageSize := dynamoPageSize(params)
	startIdx := 0
	if esk, ok := params["ExclusiveStartKey"]; ok && esk != nil {
		startIdx = parseDynamoPageTokenAny(esk, len(snapshot))
	}
	end := startIdx + pageSize
	var lastKey any
	if end < len(snapshot) {
		lastKey = encodeDynamoPageToken(end)
	} else {
		end = len(snapshot)
	}

	page := snapshot[startIdx:end]
	resp := map[string]any{
		"Count":        len(page),
		"ScannedCount": len(page),
		"Items":        page,
	}
	if lastKey != nil {
		resp["LastEvaluatedKey"] = lastKey
	}
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// --- PutItem ---

func (s *MockServer) dynamoPutItem(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	tableName := valueString(params, "TableName")
	if errFixture, ok := s.mockError("dynamodb", "PutItem", dynamoScopeID(region), region, tableName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}

	// Validate table exists (read under mu to find the fixture index).
	s.mu.Lock()
	tableIdx := -1
	for i, t := range s.world.DynamoTables {
		if dynamoTableMatches(&t, region, tableName) {
			tableIdx = i
			break
		}
	}
	s.mu.Unlock()

	if tableIdx < 0 {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException", "Requested resource not found")
		return http.StatusBadRequest, "dynamodb table not found: " + tableName
	}

	// Parse the item from the request.
	rawItem, ok := params["Item"].(map[string]any)
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "ValidationException", "missing Item")
		return http.StatusBadRequest, "dynamodb PutItem missing Item"
	}

	// Rewrite the table's item list copy-on-write.
	s.mu.Lock()
	defer s.mu.Unlock()
	table := s.world.DynamoTables[tableIdx]
	pk := table.PK

	// Find existing item by PK (and SK if present) and replace or append.
	pkVal := attrStringVal(rawItem[pk])
	skVal := ""
	if table.SK != "" {
		skVal = attrStringVal(rawItem[table.SK])
	}
	replaced := false
	newItems := make([]DynamoItemFixture, 0, len(table.Items))
	for _, existing := range table.Items {
		existingPK := attrStringVal(existing.Attrs[pk])
		existingSK := ""
		if table.SK != "" {
			existingSK = attrStringVal(existing.Attrs[table.SK])
		}
		if existingPK == pkVal && existingSK == skVal {
			newItems = append(newItems, DynamoItemFixture{Attrs: rawItem})
			replaced = true
		} else {
			newItems = append(newItems, existing)
		}
	}
	if !replaced {
		newItems = append(newItems, DynamoItemFixture{Attrs: rawItem})
	}
	// Copy-on-write: replace the table fixture's item list.
	newTable := s.world.DynamoTables[tableIdx]
	newTable.Items = newItems
	newTables := make([]DynamoTableFixture, len(s.world.DynamoTables))
	copy(newTables, s.world.DynamoTables)
	newTables[tableIdx] = newTable
	s.world.DynamoTables = newTables

	writeAWSJSON(w, map[string]any{})
	return http.StatusOK, ""
}

// --- DeleteItem ---

func (s *MockServer) dynamoDeleteItem(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	tableName := valueString(params, "TableName")
	if errFixture, ok := s.mockError("dynamodb", "DeleteItem", dynamoScopeID(region), region, tableName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}

	s.mu.Lock()
	tableIdx := -1
	for i, t := range s.world.DynamoTables {
		if dynamoTableMatches(&t, region, tableName) {
			tableIdx = i
			break
		}
	}
	s.mu.Unlock()

	if tableIdx < 0 {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException", "Requested resource not found")
		return http.StatusBadRequest, "dynamodb table not found: " + tableName
	}

	// Parse the Key from the request.
	rawKey, ok := params["Key"].(map[string]any)
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "ValidationException", "missing Key")
		return http.StatusBadRequest, "dynamodb DeleteItem missing Key"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	table := s.world.DynamoTables[tableIdx]
	pk := table.PK
	pkVal := attrStringVal(rawKey[pk])
	skVal := ""
	if table.SK != "" {
		skVal = attrStringVal(rawKey[table.SK])
	}

	newItems := make([]DynamoItemFixture, 0, len(table.Items))
	for _, existing := range table.Items {
		existingPK := attrStringVal(existing.Attrs[pk])
		existingSK := ""
		if table.SK != "" {
			existingSK = attrStringVal(existing.Attrs[table.SK])
		}
		if existingPK == pkVal && existingSK == skVal {
			continue // delete this item
		}
		newItems = append(newItems, existing)
	}

	newTable := s.world.DynamoTables[tableIdx]
	newTable.Items = newItems
	newTables := make([]DynamoTableFixture, len(s.world.DynamoTables))
	copy(newTables, s.world.DynamoTables)
	newTables[tableIdx] = newTable
	s.world.DynamoTables = newTables

	writeAWSJSON(w, map[string]any{})
	return http.StatusOK, ""
}

// --- GetItem ---

func (s *MockServer) dynamoGetItem(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	tableName := valueString(params, "TableName")
	if errFixture, ok := s.mockError("dynamodb", "GetItem", dynamoScopeID(region), region, tableName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	table := s.findDynamoTable(world, region, tableName)
	if table == nil {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException", "Requested resource not found")
		return http.StatusBadRequest, "dynamodb table not found: " + tableName
	}

	rawKey, ok := params["Key"].(map[string]any)
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "ValidationException", "missing Key")
		return http.StatusBadRequest, "dynamodb GetItem missing Key"
	}

	pk := table.PK
	pkVal := attrStringVal(rawKey[pk])
	skVal := ""
	if table.SK != "" {
		skVal = attrStringVal(rawKey[table.SK])
	}

	s.mu.Lock()
	snapshot := snapshotTable(table)
	s.mu.Unlock()

	for _, item := range snapshot {
		existingPK := attrStringVal(item[pk])
		existingSK := ""
		if table.SK != "" {
			existingSK = attrStringVal(item[table.SK])
		}
		if existingPK == pkVal && existingSK == skVal {
			writeAWSJSON(w, map[string]any{"Item": item})
			return http.StatusOK, ""
		}
	}

	// Item not found — return empty Item (the SDK deserializes nil Item).
	writeAWSJSON(w, map[string]any{})
	return http.StatusOK, ""
}

// --- helpers ---

// findDynamoTable finds a table fixture for the given region and table name.
// Holds no lock; callers must hold mu or use worldSnapshot().
func (s *MockServer) findDynamoTable(world World, region, tableName string) *DynamoTableFixture {
	for i := range world.DynamoTables {
		if dynamoTableMatches(&world.DynamoTables[i], region, tableName) {
			t := world.DynamoTables[i]
			return &t
		}
	}
	return nil
}

func dynamoTableMatches(t *DynamoTableFixture, region, tableName string) bool {
	if t.TableName != tableName {
		return false
	}
	if t.Region != "" && t.Region != region {
		return false
	}
	return true
}

// snapshotTable converts a table's items to the wire AttributeValue map format.
// Each item is a map[string]any where values are DynamoDB JSON wire objects.
// Called under mu; returns a snapshot safe to read without the lock.
func snapshotTable(table *DynamoTableFixture) []map[string]any {
	out := make([]map[string]any, 0, len(table.Items))
	for _, item := range table.Items {
		out = append(out, item.Attrs)
	}
	return out
}

// resolveIndexSchema returns the PK and SK attribute names for the given index.
// An empty indexName returns the base table's key schema.
func resolveIndexSchema(table *DynamoTableFixture, indexName string) (pk, sk string) {
	if indexName == "" {
		return table.PK, table.SK
	}
	for _, gsi := range table.GSIs {
		if gsi.Name == indexName {
			return gsi.PK, gsi.SK
		}
	}
	return table.PK, table.SK
}

// extractPKValueFromExpr extracts the PK value from params, looking first at
// ExpressionAttributeValues for ":pk" (the convention the cluster uses). Falls
// back to "KeyConditionExpression" string parsing. This is a conservative
// heuristic covering the cluster's query pattern; a full evaluator is not
// needed for the integration test oracle.
func extractPKValueFromExpr(params map[string]any) string {
	// ExpressionAttributeValues is a map[string]AttributeValue wire object.
	// The cluster uses ":pk" as the placeholder.
	eav, ok := params["ExpressionAttributeValues"].(map[string]any)
	if !ok {
		return ""
	}
	pkAv, ok := eav[":pk"].(map[string]any)
	if !ok {
		return ""
	}
	if s, ok := pkAv["S"].(string); ok {
		return s
	}
	if n, ok := pkAv["N"].(string); ok {
		return n
	}
	return ""
}

// attrEquals reports whether a DynamoDB wire AttributeValue map equals val
// (string or number comparison).
func attrEquals(av any, val string) bool {
	m, ok := av.(map[string]any)
	if !ok {
		return false
	}
	if s, ok := m["S"].(string); ok {
		return s == val
	}
	if n, ok := m["N"].(string); ok {
		return n == val
	}
	return false
}

// attrStringVal extracts the string representation from a DynamoDB wire
// AttributeValue map ("S" or "N" member).
func attrStringVal(av any) string {
	m, ok := av.(map[string]any)
	if !ok {
		// Handle the case where the fixture stored it as a plain string
		// (non-standard, but defensive).
		if s, ok := av.(string); ok {
			return s
		}
		return ""
	}
	if s, ok := m["S"].(string); ok {
		return s
	}
	if n, ok := m["N"].(string); ok {
		return n
	}
	return ""
}

// dynamoPageSize returns the page size from the Limit parameter (default 100).
func dynamoPageSize(params map[string]any) int {
	if v, ok := params["Limit"]; ok {
		switch n := v.(type) {
		case float64:
			if n > 0 {
				return int(n)
			}
		case json.Number:
			if i, err := n.Int64(); err == nil && i > 0 {
				return int(i)
			}
		case string:
			// form-encoded
			if n != "" {
				var i int
				if _, err := jsonParseInt(n, &i); err == nil && i > 0 {
					return i
				}
			}
		}
	}
	return 100
}

func jsonParseInt(s string, dst *int) (bool, error) {
	var n json.Number
	if err := json.Unmarshal([]byte(s), &n); err != nil {
		return false, err
	}
	i, err := n.Int64()
	if err != nil {
		return false, err
	}
	*dst = int(i)
	return true, nil
}

// encodeDynamoPageToken encodes a page offset as a DynamoDB LastEvaluatedKey
// wire object. We use a synthetic {"S":"dynamo-page-<offset>"} key so the
// SDK round-trip treats it as a valid (if fake) exclusive start key.
func encodeDynamoPageToken(offset int) map[string]any {
	return map[string]any{
		"_mock_page_token": map[string]any{
			"S": strings.Join([]string{"dynamo-page", jsonIntStr(offset)}, "-"),
		},
	}
}

// parseDynamoPageToken decodes a page offset from the ExclusiveStartKey string
// (for form-encoded transports). Returns 0 if the token is not a mock page token.
func parseDynamoPageToken(esk string, maxLen int) int {
	var m map[string]any
	if err := json.Unmarshal([]byte(esk), &m); err != nil {
		return 0
	}
	return parseDynamoPageTokenMap(m, maxLen)
}

// parseDynamoPageTokenAny decodes a page offset from the ExclusiveStartKey
// as received from JSON body params (a map[string]any, not a JSON string).
// DynamoDB awsJson1.0 bodies carry ExclusiveStartKey as a nested object, not
// as a serialized string, so valueString() returns "" and we need this variant.
func parseDynamoPageTokenAny(esk any, maxLen int) int {
	switch v := esk.(type) {
	case map[string]any:
		return parseDynamoPageTokenMap(v, maxLen)
	case string:
		return parseDynamoPageToken(v, maxLen)
	}
	return 0
}

func parseDynamoPageTokenMap(m map[string]any, maxLen int) int {
	tok, ok := m["_mock_page_token"].(map[string]any)
	if !ok {
		return 0
	}
	s, _ := tok["S"].(string)
	const prefix = "dynamo-page-"
	if !strings.HasPrefix(s, prefix) {
		return 0
	}
	var n int
	rest := s[len(prefix):]
	if _, err := jsonParseInt(rest, &n); err != nil {
		return 0
	}
	if n < 0 || n > maxLen {
		return 0
	}
	return n
}

func jsonIntStr(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// dynamoScopeID is an alias for scopeID used within this file to avoid
// redeclaration (scopeID is defined in generator.go).
func dynamoScopeID(region string) string { return scopeID(region) }

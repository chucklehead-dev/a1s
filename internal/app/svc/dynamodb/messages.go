package dynamodb

import dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

// SchemaReadyMsg delivers the resolved TableSchema after a DescribeTable call.
// Gen guards against stale loads (the overlay was closed and reopened).
// TableName identifies which table's schema arrived so the handler can cache
// it regardless of whether the viewer is still on the same table.
type SchemaReadyMsg struct {
	Gen       int
	TableName string
	Schema    TableSchema
	Err       error
}

// QueryPageMsg delivers one page of Query results. Gen + QueryID attribute the
// result to the live query so stale pages (from a superseded query) are dropped.
type QueryPageMsg struct {
	Gen     int
	QueryID int
	Items   []map[string]dbtypes.AttributeValue
	// LastKey is the ExclusiveStartKey for the next page; nil when done.
	LastKey map[string]dbtypes.AttributeValue
	Err     error
}

// ScanPageMsg delivers one page of Scan results. Gen + ScanID guard staleness.
type ScanPageMsg struct {
	Gen    int
	ScanID int
	Items  []map[string]dbtypes.AttributeValue
	// LastKey is the ExclusiveStartKey for the next page; nil when done.
	LastKey map[string]dbtypes.AttributeValue
	Err     error
}

// PutItemResultMsg reports the outcome of a PutItem call. Gen + OpID guard
// staleness (the edit/create confirm overlay may have been closed).
type PutItemResultMsg struct {
	Gen  int
	OpID int
	Err  error
}

// DeleteItemResultMsg reports the outcome of a DeleteItem call. Gen + OpID
// guard staleness.
type DeleteItemResultMsg struct {
	Gen  int
	OpID int
	Err  error
}

// GetItemResultMsg delivers the fresh item JSON for an edit. Gen + OpID + Key
// guard staleness.
type GetItemResultMsg struct {
	Gen  int
	OpID int
	Key  string // the item's primary key as a display string
	Item map[string]dbtypes.AttributeValue
	Err  error
}

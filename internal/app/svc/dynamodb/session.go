package dynamodb

import (
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// Session carries the cluster's construction-stable dependencies and the
// per-table schema cache. The cache is keyed by table name; it is populated
// on the first DescribeTable call and reused for subsequent query/scan opens.
type Session struct {
	// Client is the DynamoDB client for the origin scope, resolved app-side at
	// open time from the row's origin-scope region — never the active browser
	// scope's client.
	Client awsclient.DynamoClient

	// TableName is the DynamoDB table being viewed.
	TableName string

	// SchemaCache maps table names to their resolved key schemas (including
	// GSIs). Populated on first DescribeTable; cached for the cluster lifetime.
	SchemaCache map[string]TableSchema
}

// TableSchema holds the key schema and GSI definitions for a table.
type TableSchema struct {
	// PK is the name of the partition key attribute.
	PK string
	// SK is the name of the sort key attribute, empty if the table has no SK.
	SK string
	// PKType is the AttributeType of the partition key (S, N, or B).
	PKType string
	// SKType is the AttributeType of the sort key.
	SKType string
	// GSIs is the list of GSIs defined on the table, in DescribeTable order.
	GSIs []GSISchema
}

// GSISchema is one Global Secondary Index's key schema.
type GSISchema struct {
	// Name is the GSI name as returned by DescribeTable.
	Name string
	// PK is the GSI's partition key attribute name.
	PK string
	// SK is the GSI's sort key attribute name, empty if single-key GSI.
	SK string
	// PKType is the AttributeType of the GSI partition key.
	PKType string
	// SKType is the AttributeType of the GSI sort key.
	SKType string
}

// NewSession builds a Session for the given table. SchemaCache is initialized
// empty and populated lazily on first use.
func NewSession(client awsclient.DynamoClient, tableName string) Session {
	return Session{
		Client:      client,
		TableName:   tableName,
		SchemaCache: make(map[string]TableSchema),
	}
}

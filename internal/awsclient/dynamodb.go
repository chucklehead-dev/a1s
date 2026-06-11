package awsclient

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// DynamoTableDescriber describes a DynamoDB table's key schema and GSIs.
// Scoped to the operations the svc/dynamodb cluster needs.
type DynamoTableDescriber interface {
	DescribeTable(ctx context.Context, params *dynamodb.DescribeTableInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error)
}

// DynamoQuerier queries or scans a DynamoDB table and writes items via PutItem.
type DynamoQuerier interface {
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	Scan(ctx context.Context, params *dynamodb.ScanInput, optFns ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error)
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
}

// DynamoClient is the combined DynamoDB client interface used by svc/dynamodb.
type DynamoClient interface {
	DynamoTableDescriber
	DynamoQuerier
}

// DynamoSDKAdapter is the SDK-backed adapter satisfying DynamoClient.
// Construction is app-side (awsSession.dynamoClient()); this type is in
// internal/awsclient so testworld can use the same interface.
type DynamoSDKAdapter struct {
	Client *dynamodb.Client
}

func (a DynamoSDKAdapter) DescribeTable(ctx context.Context, params *dynamodb.DescribeTableInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	return a.Client.DescribeTable(ctx, params, optFns...)
}

func (a DynamoSDKAdapter) Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	return a.Client.Query(ctx, params, optFns...)
}

func (a DynamoSDKAdapter) Scan(ctx context.Context, params *dynamodb.ScanInput, optFns ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	return a.Client.Scan(ctx, params, optFns...)
}

func (a DynamoSDKAdapter) PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	return a.Client.PutItem(ctx, params, optFns...)
}

func (a DynamoSDKAdapter) DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	return a.Client.DeleteItem(ctx, params, optFns...)
}

func (a DynamoSDKAdapter) GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return a.Client.GetItem(ctx, params, optFns...)
}

// AttributeValueToString converts a DynamoDB AttributeValue to a display string.
// Exported so testworld and the cluster can share the conversion.
func AttributeValueToString(av dbtypes.AttributeValue) string {
	switch v := av.(type) {
	case *dbtypes.AttributeValueMemberS:
		return v.Value
	case *dbtypes.AttributeValueMemberN:
		return v.Value
	case *dbtypes.AttributeValueMemberBOOL:
		if v.Value {
			return "true"
		}
		return "false"
	case *dbtypes.AttributeValueMemberNULL:
		return "null"
	case *dbtypes.AttributeValueMemberB:
		return "<binary>"
	case *dbtypes.AttributeValueMemberSS:
		return "<string-set>"
	case *dbtypes.AttributeValueMemberNS:
		return "<number-set>"
	case *dbtypes.AttributeValueMemberBS:
		return "<binary-set>"
	case *dbtypes.AttributeValueMemberL:
		return "<list>"
	case *dbtypes.AttributeValueMemberM:
		return "<map>"
	default:
		return ""
	}
}

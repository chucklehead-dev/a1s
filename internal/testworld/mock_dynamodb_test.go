package testworld

// Smithy-fidelity round-trips for DynamoDB: DescribeTable, Query, Scan,
// PutItem, DeleteItem, GetItem. The REAL generated dynamodb client drives the
// mock so the generated awsJson1.0 deserializers prove the wire shapes
// (X-Amz-Target routing, AttributeValue encoding, pagination) match the smithy
// model. Every key in mock_dynamodb.go's wire maps derives from the generated
// dynamodb/types structs; these tests are the proof.

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"
)

// dynamoWorld builds a test world with a DynamoDB table fixture.
func dynamoWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 42, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.DynamoTables = []DynamoTableFixture{
		{
			Region:    region,
			TableName: "test-table",
			PK:        "pk",
			PKType:    "S",
			SK:        "sk",
			SKType:    "S",
			GSIs: []DynamoGSIFixture{
				{Name: "gsi-by-category", PK: "category", PKType: "S"},
			},
			Items: []DynamoItemFixture{
				{Attrs: map[string]any{
					"pk":       map[string]any{"S": "user#1"},
					"sk":       map[string]any{"S": "profile"},
					"name":     map[string]any{"S": "Alice"},
					"age":      map[string]any{"N": "30"},
					"active":   map[string]any{"BOOL": true},
					"category": map[string]any{"S": "premium"},
				}},
				{Attrs: map[string]any{
					"pk":       map[string]any{"S": "user#1"},
					"sk":       map[string]any{"S": "orders#2024"},
					"count":    map[string]any{"N": "5"},
					"category": map[string]any{"S": "premium"},
				}},
				{Attrs: map[string]any{
					"pk":       map[string]any{"S": "user#2"},
					"sk":       map[string]any{"S": "profile"},
					"name":     map[string]any{"S": "Bob"},
					"age":      map[string]any{"N": "25"},
					"active":   map[string]any{"BOOL": false},
					"category": map[string]any{"S": "basic"},
				}},
			},
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "dynamodb")
	return world
}

func dynamoTestClient(t *testing.T, world World) *dynamodb.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return dynamodb.New(dynamodb.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
}

// TestMockServerModelsDynamoDescribeTable round-trips DescribeTable through the
// real SDK client, proving the wire response shape matches the smithy model.
func TestMockServerModelsDynamoDescribeTable(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	out, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String("test-table"),
	})
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	if out.Table == nil {
		t.Fatal("DescribeTable returned nil Table")
	}
	if aws.ToString(out.Table.TableName) != "test-table" {
		t.Errorf("TableName = %q, want %q", aws.ToString(out.Table.TableName), "test-table")
	}

	// Key schema: PK=pk (HASH), SK=sk (RANGE).
	if len(out.Table.KeySchema) != 2 {
		t.Fatalf("KeySchema len = %d, want 2", len(out.Table.KeySchema))
	}
	var pkName, skName string
	for _, ks := range out.Table.KeySchema {
		if ks.KeyType == dbtypes.KeyTypeHash {
			pkName = aws.ToString(ks.AttributeName)
		}
		if ks.KeyType == dbtypes.KeyTypeRange {
			skName = aws.ToString(ks.AttributeName)
		}
	}
	if pkName != "pk" {
		t.Errorf("PK attribute = %q, want %q", pkName, "pk")
	}
	if skName != "sk" {
		t.Errorf("SK attribute = %q, want %q", skName, "sk")
	}

	// GSI is present.
	if len(out.Table.GlobalSecondaryIndexes) != 1 {
		t.Fatalf("GSI count = %d, want 1", len(out.Table.GlobalSecondaryIndexes))
	}
	if aws.ToString(out.Table.GlobalSecondaryIndexes[0].IndexName) != "gsi-by-category" {
		t.Errorf("GSI name = %q, want %q", aws.ToString(out.Table.GlobalSecondaryIndexes[0].IndexName), "gsi-by-category")
	}

	// AttributeDefinitions covers all key attributes.
	attrNames := map[string]bool{}
	for _, ad := range out.Table.AttributeDefinitions {
		attrNames[aws.ToString(ad.AttributeName)] = true
	}
	for _, expected := range []string{"pk", "sk", "category"} {
		if !attrNames[expected] {
			t.Errorf("AttributeDefinitions missing %q", expected)
		}
	}
}

// TestMockServerModelsDynamoDescribeTableNotFound proves the mock returns a
// typed ResourceNotFoundException for unknown tables.
func TestMockServerModelsDynamoDescribeTableNotFound(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	_, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String("no-such-table"),
	})
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected smithy.APIError, got %T: %v", err, err)
	}
	if apiErr.ErrorCode() != "ResourceNotFoundException" {
		t.Errorf("error code = %q, want ResourceNotFoundException", apiErr.ErrorCode())
	}
}

// TestMockServerModelsDynamoQuery round-trips Query through the real SDK client.
func TestMockServerModelsDynamoQuery(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	out, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String("test-table"),
		KeyConditionExpression: aws.String("#pk = :pk"),
		ExpressionAttributeNames: map[string]string{
			"#pk": "pk",
		},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":pk": &dbtypes.AttributeValueMemberS{Value: "user#1"},
		},
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	// user#1 has 2 items (profile + orders#2024).
	if len(out.Items) != 2 {
		t.Errorf("Query returned %d items, want 2", len(out.Items))
	}
	// LastEvaluatedKey is nil when all results fit on one page.
	if out.LastEvaluatedKey != nil {
		t.Errorf("LastEvaluatedKey should be nil for a full result")
	}
	// Each item has the pk attribute as an S type.
	for i, item := range out.Items {
		pkAttr, ok := item["pk"]
		if !ok {
			t.Errorf("item[%d] missing pk attribute", i)
			continue
		}
		s, ok := pkAttr.(*dbtypes.AttributeValueMemberS)
		if !ok {
			t.Errorf("item[%d] pk is %T, want *dbtypes.AttributeValueMemberS", i, pkAttr)
			continue
		}
		if s.Value != "user#1" {
			t.Errorf("item[%d] pk = %q, want %q", i, s.Value, "user#1")
		}
	}
}

// TestMockServerModelsDynamoQueryNoResults proves Query returns 0 items when
// no item matches the PK value.
func TestMockServerModelsDynamoQueryNoResults(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	out, err := client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String("test-table"),
		KeyConditionExpression: aws.String("#pk = :pk"),
		ExpressionAttributeNames: map[string]string{
			"#pk": "pk",
		},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":pk": &dbtypes.AttributeValueMemberS{Value: "nonexistent"},
		},
	})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(out.Items) != 0 {
		t.Errorf("Query returned %d items, want 0", len(out.Items))
	}
}

// TestMockServerModelsDynamoScan round-trips Scan through the real SDK client.
func TestMockServerModelsDynamoScan(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	out, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String("test-table"),
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	// All 3 items fit on one page (default limit 100).
	if len(out.Items) != 3 {
		t.Errorf("Scan returned %d items, want 3", len(out.Items))
	}
	if out.LastEvaluatedKey != nil {
		t.Errorf("LastEvaluatedKey should be nil for a one-page scan")
	}
}

// TestMockServerModelsDynamoScanPagination proves Scan pagination returns
// correct item counts and last-evaluated-key tokens.
func TestMockServerModelsDynamoScanPagination(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	// Request page of 2 from 3 items.
	out1, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String("test-table"),
		Limit:     aws.Int32(2),
	})
	if err != nil {
		t.Fatalf("Scan page 1: %v", err)
	}
	if len(out1.Items) != 2 {
		t.Errorf("page 1 returned %d items, want 2", len(out1.Items))
	}
	if out1.LastEvaluatedKey == nil {
		t.Fatal("page 1 should have LastEvaluatedKey (more items available)")
	}

	// Fetch next page.
	out2, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName:         aws.String("test-table"),
		Limit:             aws.Int32(2),
		ExclusiveStartKey: out1.LastEvaluatedKey,
	})
	if err != nil {
		t.Fatalf("Scan page 2: %v", err)
	}
	if len(out2.Items) != 1 {
		t.Errorf("page 2 returned %d items, want 1", len(out2.Items))
	}
	if out2.LastEvaluatedKey != nil {
		t.Errorf("page 2 should have no LastEvaluatedKey (no more items)")
	}
}

// TestMockServerModelsDynamoPutItem proves PutItem creates or replaces an item
// and the change is visible in a subsequent Scan.
func TestMockServerModelsDynamoPutItem(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	// Put a new item.
	_, err := client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String("test-table"),
		Item: map[string]dbtypes.AttributeValue{
			"pk":   &dbtypes.AttributeValueMemberS{Value: "user#99"},
			"sk":   &dbtypes.AttributeValueMemberS{Value: "profile"},
			"name": &dbtypes.AttributeValueMemberS{Value: "Carol"},
		},
	})
	if err != nil {
		t.Fatalf("PutItem: %v", err)
	}

	// Scan to confirm the item is present.
	out, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String("test-table"),
	})
	if err != nil {
		t.Fatalf("Scan after PutItem: %v", err)
	}
	if len(out.Items) != 4 { // 3 original + 1 new
		t.Errorf("Scan returned %d items, want 4 after PutItem", len(out.Items))
	}

	// Verify the new item has the expected pk attribute.
	found := false
	for _, item := range out.Items {
		pkAttr, ok := item["pk"]
		if !ok {
			continue
		}
		if s, ok := pkAttr.(*dbtypes.AttributeValueMemberS); ok && s.Value == "user#99" {
			found = true
			break
		}
	}
	if !found {
		t.Error("PutItem item not found in subsequent Scan")
	}
}

// TestMockServerModelsDynamoDeleteItem proves DeleteItem removes an item and
// the change is visible in a subsequent Scan.
func TestMockServerModelsDynamoDeleteItem(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	// Delete user#2 / profile.
	_, err := client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String("test-table"),
		Key: map[string]dbtypes.AttributeValue{
			"pk": &dbtypes.AttributeValueMemberS{Value: "user#2"},
			"sk": &dbtypes.AttributeValueMemberS{Value: "profile"},
		},
	})
	if err != nil {
		t.Fatalf("DeleteItem: %v", err)
	}

	// Scan to confirm the item is gone.
	out, err := client.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String("test-table"),
	})
	if err != nil {
		t.Fatalf("Scan after DeleteItem: %v", err)
	}
	if len(out.Items) != 2 { // 3 original - 1 deleted
		t.Errorf("Scan returned %d items, want 2 after DeleteItem", len(out.Items))
	}
}

// TestMockServerModelsDynamoGetItem proves GetItem returns the correct item by
// primary key.
func TestMockServerModelsDynamoGetItem(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String("test-table"),
		Key: map[string]dbtypes.AttributeValue{
			"pk": &dbtypes.AttributeValueMemberS{Value: "user#1"},
			"sk": &dbtypes.AttributeValueMemberS{Value: "profile"},
		},
	})
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if out.Item == nil {
		t.Fatal("GetItem returned nil Item")
	}
	nameAttr, ok := out.Item["name"]
	if !ok {
		t.Fatal("Item missing name attribute")
	}
	s, ok := nameAttr.(*dbtypes.AttributeValueMemberS)
	if !ok {
		t.Fatalf("name is %T, want *dbtypes.AttributeValueMemberS", nameAttr)
	}
	if s.Value != "Alice" {
		t.Errorf("name = %q, want %q", s.Value, "Alice")
	}

	// Numeric attribute.
	ageAttr, ok := out.Item["age"]
	if !ok {
		t.Fatal("Item missing age attribute")
	}
	n, ok := ageAttr.(*dbtypes.AttributeValueMemberN)
	if !ok {
		t.Fatalf("age is %T, want *dbtypes.AttributeValueMemberN", ageAttr)
	}
	if n.Value != "30" {
		t.Errorf("age = %q, want %q", n.Value, "30")
	}

	// Boolean attribute.
	activeAttr, ok := out.Item["active"]
	if !ok {
		t.Fatal("Item missing active attribute")
	}
	b, ok := activeAttr.(*dbtypes.AttributeValueMemberBOOL)
	if !ok {
		t.Fatalf("active is %T, want *dbtypes.AttributeValueMemberBOOL", activeAttr)
	}
	if !b.Value {
		t.Errorf("active = %v, want true", b.Value)
	}
}

// TestMockServerModelsDynamoGetItemMissing proves GetItem returns an empty
// item (nil Item in the output) for a key that doesn't exist.
func TestMockServerModelsDynamoGetItemMissing(t *testing.T) {
	world := dynamoWorld(t)
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String("test-table"),
		Key: map[string]dbtypes.AttributeValue{
			"pk": &dbtypes.AttributeValueMemberS{Value: "nonexistent"},
			"sk": &dbtypes.AttributeValueMemberS{Value: "profile"},
		},
	})
	if err != nil {
		t.Fatalf("GetItem for missing item: %v", err)
	}
	// The mock returns an empty body {} which the SDK decodes as nil Item.
	if len(out.Item) != 0 {
		t.Errorf("Item should be empty for missing key; got %v", out.Item)
	}
}

// TestMockServerModelsDynamoMockError proves the mock error fixture fires for
// modeled DynamoDB errors (permanent). AccessDeniedException is non-retriable
// so the SDK surfaces it directly rather than retrying transparently.
// Times=0 means permanent: every call fails.
func TestMockServerModelsDynamoMockError(t *testing.T) {
	world := dynamoWorld(t)
	world.Errors = append(world.Errors, MockError{
		Service:   "dynamodb",
		Operation: "DescribeTable",
		Code:      "AccessDeniedException",
		Message:   "User is not authorized",
		Status:    400,
		Times:     0, // permanent: every call fails
	})
	client := dynamoTestClient(t, world)
	ctx := context.Background()

	// Both calls should fail with the modeled permanent error.
	for attempt := 1; attempt <= 2; attempt++ {
		_, err := client.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String("test-table")})
		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("attempt %d: expected smithy.APIError, got %T: %v", attempt, err, err)
		}
		if apiErr.ErrorCode() != "AccessDeniedException" {
			t.Errorf("attempt %d: error code = %q, want AccessDeniedException", attempt, apiErr.ErrorCode())
		}
	}
}

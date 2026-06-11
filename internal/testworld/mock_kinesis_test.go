package testworld

// Smithy-fidelity round-trips for the Kinesis operations: the REAL generated
// kinesis client drives the mock so the generated awsJson1.1 deserializers
// prove the wire shapes (UpperCamel keys, base64 Data blob, epoch-seconds
// float timestamp) match the smithy models.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	ktypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
)

func TestMockServerModelsKinesisListShards(t *testing.T) {
	world := World{
		Regions:  []string{"us-east-1"},
		Accounts: []Account{{ID: "111111111111", Name: "Test"}},
		KinesisShards: []KinesisShardFixture{
			{StreamName: "test-stream", ShardID: "shardId-000000000000"},
			{StreamName: "test-stream", ShardID: "shardId-000000000001", ParentShardID: "shardId-000000000000"},
		},
		AWSMock: AWSMock{AllowedServices: []string{"kinesis"}},
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := kinesis.New(kinesis.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	out, err := client.ListShards(ctx, &kinesis.ListShardsInput{
		StreamName: aws.String("test-stream"),
	})
	if err != nil {
		t.Fatalf("ListShards: %v", err)
	}
	if len(out.Shards) != 2 {
		t.Fatalf("got %d shards, want 2", len(out.Shards))
	}
	// Verify generated-type field access works: ShardId is a *string.
	if aws.ToString(out.Shards[0].ShardId) != "shardId-000000000000" {
		t.Errorf("shard[0].ShardId = %q, want shardId-000000000000", aws.ToString(out.Shards[0].ShardId))
	}
	if out.Shards[0].ParentShardId != nil {
		t.Errorf("shard[0].ParentShardId = %q, want nil", aws.ToString(out.Shards[0].ParentShardId))
	}
	if aws.ToString(out.Shards[1].ParentShardId) != "shardId-000000000000" {
		t.Errorf("shard[1].ParentShardId = %q, want shardId-000000000000", aws.ToString(out.Shards[1].ParentShardId))
	}

	// Unknown stream → ResourceNotFoundException from generated types.
	_, err = client.ListShards(ctx, &kinesis.ListShardsInput{
		StreamName: aws.String("nonexistent"),
	})
	if err == nil {
		t.Fatal("expected error for unknown stream, got nil")
	}
}

func TestMockServerModelsKinesisGetShardIterator(t *testing.T) {
	world := World{
		Regions:  []string{"us-east-1"},
		Accounts: []Account{{ID: "111111111111", Name: "Test"}},
		KinesisShards: []KinesisShardFixture{
			{StreamName: "test-stream", ShardID: "shardId-000000000000"},
		},
		KinesisRecords: []KinesisRecordFixture{
			{StreamName: "test-stream", ShardID: "shardId-000000000000", SequenceIndex: 0, PartitionKey: "pk-0", Data: "record-0"},
			{StreamName: "test-stream", ShardID: "shardId-000000000000", SequenceIndex: 1, PartitionKey: "pk-1", Data: "record-1"},
			{StreamName: "test-stream", ShardID: "shardId-000000000000", SequenceIndex: 2, PartitionKey: "pk-2", Data: "record-2"},
		},
		AWSMock: AWSMock{AllowedServices: []string{"kinesis"}},
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := kinesis.New(kinesis.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	// TRIM_HORIZON: start from offset 0.
	out, err := client.GetShardIterator(ctx, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String("test-stream"),
		ShardId:           aws.String("shardId-000000000000"),
		ShardIteratorType: ktypes.ShardIteratorTypeTrimHorizon,
	})
	if err != nil {
		t.Fatalf("GetShardIterator TRIM_HORIZON: %v", err)
	}
	it := aws.ToString(out.ShardIterator)
	if it == "" {
		t.Fatal("got empty ShardIterator")
	}

	// Read all records from TRIM_HORIZON.
	recs, err := client.GetRecords(ctx, &kinesis.GetRecordsInput{ShardIterator: aws.String(it)})
	if err != nil {
		t.Fatalf("GetRecords: %v", err)
	}
	if len(recs.Records) != 3 {
		t.Fatalf("got %d records from TRIM_HORIZON, want 3", len(recs.Records))
	}
	// Verify Data is correctly decoded from the base64 blob wire format.
	for i, r := range recs.Records {
		want := "record-" + string(rune('0'+i))
		got := string(r.Data)
		if got != want {
			t.Errorf("record[%d].Data = %q, want %q", i, got, want)
		}
		if aws.ToString(r.PartitionKey) == "" {
			t.Errorf("record[%d] missing PartitionKey", i)
		}
		if aws.ToString(r.SequenceNumber) == "" {
			t.Errorf("record[%d] missing SequenceNumber", i)
		}
		if r.ApproximateArrivalTimestamp == nil || r.ApproximateArrivalTimestamp.IsZero() {
			t.Errorf("record[%d] has zero ApproximateArrivalTimestamp", i)
		}
	}

	// LATEST: start after all existing records — GetRecords returns none.
	latestOut, err := client.GetShardIterator(ctx, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String("test-stream"),
		ShardId:           aws.String("shardId-000000000000"),
		ShardIteratorType: ktypes.ShardIteratorTypeLatest,
	})
	if err != nil {
		t.Fatalf("GetShardIterator LATEST: %v", err)
	}
	latestRecs, err := client.GetRecords(ctx, &kinesis.GetRecordsInput{
		ShardIterator: latestOut.ShardIterator,
	})
	if err != nil {
		t.Fatalf("GetRecords from LATEST: %v", err)
	}
	if len(latestRecs.Records) != 0 {
		t.Errorf("LATEST iterator returned %d records, want 0", len(latestRecs.Records))
	}

	// NextShardIterator must be present (shard is open).
	if aws.ToString(latestRecs.NextShardIterator) == "" {
		t.Error("NextShardIterator is empty; expected continuation token for open shard")
	}
}

func TestMockServerModelsKinesisGetRecordsPaged(t *testing.T) {
	world := World{
		Regions:  []string{"us-east-1"},
		Accounts: []Account{{ID: "111111111111", Name: "Test"}},
		KinesisShards: []KinesisShardFixture{
			{StreamName: "test-stream", ShardID: "shardId-000000000000"},
		},
		KinesisRecords: func() []KinesisRecordFixture {
			recs := make([]KinesisRecordFixture, 5)
			for i := range recs {
				recs[i] = KinesisRecordFixture{
					StreamName:    "test-stream",
					ShardID:       "shardId-000000000000",
					SequenceIndex: i,
					PartitionKey:  "pk",
					Data:          "msg-" + string(rune('0'+i)),
					ArrivalTime:   time.Now().Add(time.Duration(i) * time.Second).UnixMilli(),
				}
			}
			return recs
		}(),
		AWSMock: AWSMock{AllowedServices: []string{"kinesis"}},
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := kinesis.New(kinesis.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	iterOut, err := client.GetShardIterator(ctx, &kinesis.GetShardIteratorInput{
		StreamName:        aws.String("test-stream"),
		ShardId:           aws.String("shardId-000000000000"),
		ShardIteratorType: ktypes.ShardIteratorTypeTrimHorizon,
	})
	if err != nil {
		t.Fatalf("GetShardIterator: %v", err)
	}

	// Page through with Limit=2 to prove token chaining works.
	var all []string
	iter := iterOut.ShardIterator
	pages := 0
	for {
		page, err := client.GetRecords(ctx, &kinesis.GetRecordsInput{
			ShardIterator: iter,
			Limit:         aws.Int32(2),
		})
		if err != nil {
			t.Fatalf("GetRecords page %d: %v", pages, err)
		}
		pages++
		for _, r := range page.Records {
			all = append(all, string(r.Data))
		}
		if len(page.Records) == 0 {
			break // exhausted
		}
		iter = page.NextShardIterator
	}
	if pages < 3 {
		t.Fatalf("expected at least 3 pages with Limit=2, got %d", pages)
	}
	if len(all) != 5 {
		t.Fatalf("got %d records total, want 5", len(all))
	}
	for i, msg := range all {
		want := "msg-" + string(rune('0'+i))
		if msg != want {
			t.Errorf("record[%d] = %q, want %q", i, msg, want)
		}
	}
}

func TestMockServerModelsKinesisPutRecord(t *testing.T) {
	world := World{
		Regions:  []string{"us-east-1"},
		Accounts: []Account{{ID: "111111111111", Name: "Test"}},
		KinesisShards: []KinesisShardFixture{
			{StreamName: "test-stream", ShardID: "shardId-000000000000"},
		},
		AWSMock: AWSMock{AllowedServices: []string{"kinesis"}},
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := kinesis.New(kinesis.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	ctx := context.Background()

	out, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName:   aws.String("test-stream"),
		PartitionKey: aws.String("my-key"),
		Data:         []byte(`{"hello":"world"}`),
	})
	if err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if aws.ToString(out.SequenceNumber) == "" {
		t.Error("PutRecord returned empty SequenceNumber")
	}
	if aws.ToString(out.ShardId) != "shardId-000000000000" {
		t.Errorf("PutRecord ShardId = %q, want shardId-000000000000", aws.ToString(out.ShardId))
	}

	// Deterministic: same PartitionKey produces the same SequenceNumber.
	out2, err := client.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName:   aws.String("test-stream"),
		PartitionKey: aws.String("my-key"),
		Data:         []byte(`other data`),
	})
	if err != nil {
		t.Fatalf("PutRecord (2nd): %v", err)
	}
	if aws.ToString(out.SequenceNumber) != aws.ToString(out2.SequenceNumber) {
		t.Errorf("determinism broken: 1st=%q 2nd=%q", aws.ToString(out.SequenceNumber), aws.ToString(out2.SequenceNumber))
	}
}

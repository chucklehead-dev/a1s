package awsclient

// Kinesis shard tailer seam: narrow interfaces for the operations the
// svc/kinesis cluster needs — ListShards, GetShardIterator, GetRecords, and
// PutRecord — plus the SDK-backed adapters. All aws-sdk-go-v2 usage stays
// here per the layering rules in docs/ARCHITECTURE.md.

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	ktypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
)

// KinesisShard is one shard summary from ListShards.
type KinesisShard struct {
	ShardID       string
	ParentShardID string
}

// KinesisIteratorType is the shard-iterator type to request. Only the
// subset the tailer supports is modeled; enhanced fan-out is not.
type KinesisIteratorType string

const (
	KinesisIteratorTypeLatest              KinesisIteratorType = "LATEST"
	KinesisIteratorTypeTrimHorizon         KinesisIteratorType = "TRIM_HORIZON"
	KinesisIteratorTypeAtTimestamp         KinesisIteratorType = "AT_TIMESTAMP"
	KinesisIteratorTypeAtSequenceNumber    KinesisIteratorType = "AT_SEQUENCE_NUMBER"
	KinesisIteratorTypeAfterSequenceNumber KinesisIteratorType = "AFTER_SEQUENCE_NUMBER"
)

// KinesisRecord is one data record polled from a shard.
type KinesisRecord struct {
	SequenceNumber              string
	PartitionKey                string
	Data                        []byte
	ApproximateArrivalTimestamp time.Time
}

// KinesisRecordsPage is the result of one GetRecords call.
type KinesisRecordsPage struct {
	Records            []KinesisRecord
	NextShardIterator  string // "" means the shard is closed (SHARD_END)
	MillisBehindLatest int64
}

// KinesisShardLister lists the open shards of a named stream.
type KinesisShardLister interface {
	ListShards(ctx context.Context, streamName string) ([]KinesisShard, error)
}

// KinesisIteratorGetter resolves a shard iterator from position parameters.
// After is the sequence number for AT/AFTER_SEQUENCE_NUMBER types; empty for
// LATEST, TRIM_HORIZON, and AT_TIMESTAMP. Timestamp is for AT_TIMESTAMP.
type KinesisIteratorGetter interface {
	GetShardIterator(ctx context.Context, streamName, shardID string, iterType KinesisIteratorType, after string, ts time.Time) (string, error)
}

// KinesisRecordReader polls one page of records from an iterator handle.
type KinesisRecordReader interface {
	GetRecords(ctx context.Context, iterator string, limit int) (KinesisRecordsPage, error)
}

// KinesisProducer puts a single record into a stream.
type KinesisProducer interface {
	PutRecord(ctx context.Context, streamName, partitionKey string, data []byte) error
}

// KinesisClient combines all four capabilities; the SDK-backed adapter
// implements it as one struct so the lazy accessor in aws_kinesis.go can
// cache a single client.
type KinesisClient interface {
	KinesisShardLister
	KinesisIteratorGetter
	KinesisRecordReader
	KinesisProducer
}

// KinesisAdapter is the production KinesisClient over an SDK kinesis.Client.
type KinesisAdapter struct{ K *kinesis.Client }

func (a KinesisAdapter) ListShards(ctx context.Context, streamName string) ([]KinesisShard, error) {
	out, err := a.K.ListShards(ctx, &kinesis.ListShardsInput{
		StreamName: aws.String(streamName),
	})
	if err != nil {
		return nil, fmt.Errorf("list shards for %s: %w", streamName, err)
	}
	shards := make([]KinesisShard, 0, len(out.Shards))
	for _, s := range out.Shards {
		shard := KinesisShard{ShardID: aws.ToString(s.ShardId)}
		if s.ParentShardId != nil {
			shard.ParentShardID = aws.ToString(s.ParentShardId)
		}
		shards = append(shards, shard)
	}
	return shards, nil
}

func (a KinesisAdapter) GetShardIterator(ctx context.Context, streamName, shardID string, iterType KinesisIteratorType, after string, ts time.Time) (string, error) {
	stype := ktypes.ShardIteratorType(string(iterType))
	input := &kinesis.GetShardIteratorInput{
		StreamName:        aws.String(streamName),
		ShardId:           aws.String(shardID),
		ShardIteratorType: stype,
	}
	if (iterType == KinesisIteratorTypeAtSequenceNumber || iterType == KinesisIteratorTypeAfterSequenceNumber) && after != "" {
		input.StartingSequenceNumber = aws.String(after)
	}
	if iterType == KinesisIteratorTypeAtTimestamp && !ts.IsZero() {
		input.Timestamp = aws.Time(ts)
	}
	out, err := a.K.GetShardIterator(ctx, input)
	if err != nil {
		return "", fmt.Errorf("get shard iterator for %s/%s: %w", streamName, shardID, err)
	}
	return aws.ToString(out.ShardIterator), nil
}

func (a KinesisAdapter) GetRecords(ctx context.Context, iterator string, limit int) (KinesisRecordsPage, error) {
	input := &kinesis.GetRecordsInput{
		ShardIterator: aws.String(iterator),
	}
	if limit > 0 {
		input.Limit = aws.Int32(int32(limit))
	}
	out, err := a.K.GetRecords(ctx, input)
	if err != nil {
		return KinesisRecordsPage{}, fmt.Errorf("get records: %w", err)
	}
	page := KinesisRecordsPage{
		Records:            make([]KinesisRecord, 0, len(out.Records)),
		MillisBehindLatest: aws.ToInt64(out.MillisBehindLatest),
	}
	if out.NextShardIterator != nil {
		page.NextShardIterator = aws.ToString(out.NextShardIterator)
	}
	for _, r := range out.Records {
		data := make([]byte, len(r.Data))
		copy(data, r.Data)
		page.Records = append(page.Records, KinesisRecord{
			SequenceNumber:              aws.ToString(r.SequenceNumber),
			PartitionKey:                aws.ToString(r.PartitionKey),
			Data:                        data,
			ApproximateArrivalTimestamp: aws.ToTime(r.ApproximateArrivalTimestamp).UTC(),
		})
	}
	return page, nil
}

func (a KinesisAdapter) PutRecord(ctx context.Context, streamName, partitionKey string, data []byte) error {
	_, err := a.K.PutRecord(ctx, &kinesis.PutRecordInput{
		StreamName:   aws.String(streamName),
		PartitionKey: aws.String(partitionKey),
		Data:         data,
	})
	if err != nil {
		return fmt.Errorf("put record to %s: %w", streamName, err)
	}
	return nil
}

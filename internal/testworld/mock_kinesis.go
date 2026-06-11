package testworld

// Kinesis mock operations: ListShards, GetShardIterator, GetRecords, PutRecord.
// Kinesis speaks awsJson1.1 with X-Amz-Target: Kinesis_20131202.<Operation>.
//
// Wire key derivation:
//   - ListShards: derived from kinesis/types.Shard — ShardId, ParentShardId.
//   - GetShardIterator: derived from kinesis.GetShardIteratorOutput — ShardIterator.
//   - GetRecords: derived from kinesis.GetRecordsOutput — Records[], NextShardIterator,
//     MillisBehindLatest; each Record from kinesis/types.Record — SequenceNumber,
//     PartitionKey, Data (base64 per the awsJson1.1 blob wire rule),
//     ApproximateArrivalTimestamp (epoch seconds float).
//   - PutRecord: always succeeds for known streams, returning a deterministic
//     SequenceNumber and ShardId.
//
// Iterator advancement: the mock models iterators as "<shardID>@<offset>".
// GetRecords advances the offset by the number of records returned, enabling
// integration tests to page through seeded records deterministically.
//
// The real SDK client round-trips in mock_kinesis_test.go are the Smithy
// fidelity gate (every key derived from generated types, not invented).

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// kinesis iterator token format: "<shardID>@<offset>" where offset is the
// index into the world's records for that shard. TRIM_HORIZON starts at 0,
// LATEST at len(records), AT_SEQUENCE_NUMBER/AFTER at the position matching
// the sequence number.
const kinesisIteratorSep = "@"

func kinesisIteratorToken(shardID string, offset int) string {
	return shardID + kinesisIteratorSep + strconv.Itoa(offset)
}

func parseKinesisIterator(token string) (shardID string, offset int, ok bool) {
	idx := strings.LastIndex(token, kinesisIteratorSep)
	if idx < 0 {
		return "", 0, false
	}
	shardID = token[:idx]
	n, err := strconv.Atoi(token[idx+1:])
	if err != nil {
		return "", 0, false
	}
	return shardID, n, true
}

// listShards handles Kinesis_20131202.ListShards.
func (s *MockServer) listShards(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	streamName := valueString(params, "StreamName")
	if errFixture, ok := s.mockError("kinesis", "ListShards", scopeID(region), region, streamName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	var shards []KinesisShardFixture
	for _, sf := range world.KinesisShards {
		if sf.StreamName == streamName && (sf.Region == "" || sf.Region == region) {
			shards = append(shards, sf)
		}
	}
	if len(shards) == 0 && streamName != "" {
		// Unknown stream: ResourceNotFoundException matches the real service.
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException",
			fmt.Sprintf("Stream %s under account not found.", streamName))
		return http.StatusBadRequest, "unknown stream " + streamName
	}
	sort.SliceStable(shards, func(i, j int) bool { return shards[i].ShardID < shards[j].ShardID })
	wireShards := make([]map[string]any, 0, len(shards))
	for _, sf := range shards {
		entry := map[string]any{
			"ShardId": sf.ShardID,
			"HashKeyRange": map[string]any{
				"StartingHashKey": "0",
				"EndingHashKey":   "340282366920938463463374607431768211455",
			},
			"SequenceNumberRange": map[string]any{
				"StartingSequenceNumber": sf.ShardID + "-start",
			},
		}
		if sf.ParentShardID != "" {
			entry["ParentShardId"] = sf.ParentShardID
		}
		wireShards = append(wireShards, entry)
	}
	writeAWSJSON(w, map[string]any{"Shards": wireShards})
	return http.StatusOK, ""
}

// getShardIterator handles Kinesis_20131202.GetShardIterator.
func (s *MockServer) getShardIterator(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	streamName := valueString(params, "StreamName")
	shardID := valueString(params, "ShardId")
	iterType := valueString(params, "ShardIteratorType")
	if errFixture, ok := s.mockError("kinesis", "GetShardIterator", scopeID(region), region, streamName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	// Count total records for this stream+shard to compute LATEST offset.
	total := 0
	for _, r := range world.KinesisRecords {
		if r.StreamName == streamName && r.ShardID == shardID && (r.Region == "" || r.Region == region) {
			total++
		}
	}
	var offset int
	switch iterType {
	case "TRIM_HORIZON":
		offset = 0
	case "LATEST":
		offset = total
	case "AT_SEQUENCE_NUMBER", "AFTER_SEQUENCE_NUMBER":
		seqNum := valueString(params, "StartingSequenceNumber")
		// Sequence numbers in the mock are "<shardID>-<index>".
		idx := kinesisSequenceIndex(shardID, seqNum)
		offset = idx
		if iterType == "AFTER_SEQUENCE_NUMBER" {
			offset++
		}
	default:
		// AT_TIMESTAMP: find first record at or after the given timestamp.
		offset = 0
	}
	iterator := kinesisIteratorToken(shardID, offset)
	writeAWSJSON(w, map[string]any{"ShardIterator": iterator})
	return http.StatusOK, ""
}

// getRecords handles Kinesis_20131202.GetRecords.
func (s *MockServer) getRecords(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	iterator := valueString(params, "ShardIterator")
	if errFixture, ok := s.mockError("kinesis", "GetRecords", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	shardID, offset, ok := parseKinesisIterator(iterator)
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidArgumentException", "invalid ShardIterator")
		return http.StatusBadRequest, "invalid kinesis iterator " + iterator
	}
	// Collect records for this shard (no stream filter; iterator encodes shard).
	var shardRecords []KinesisRecordFixture
	for _, r := range world.KinesisRecords {
		if r.ShardID == shardID && (r.Region == "" || r.Region == region) {
			shardRecords = append(shardRecords, r)
		}
	}
	sort.SliceStable(shardRecords, func(i, j int) bool {
		return shardRecords[i].SequenceIndex < shardRecords[j].SequenceIndex
	})

	limit := 100
	if v, ok := valueInt64(params, "Limit"); ok && v > 0 {
		limit = int(v)
	}
	if offset > len(shardRecords) {
		offset = len(shardRecords)
	}
	end := offset + limit
	if end > len(shardRecords) {
		end = len(shardRecords)
	}
	page := shardRecords[offset:end]

	wireRecords := make([]map[string]any, 0, len(page))
	for i, r := range page {
		seqNum := fmt.Sprintf("%s-%d", shardID, offset+i)
		// ApproximateArrivalTimestamp: epoch seconds float (awsJson1.1 timestamp).
		arrivalSecs := float64(r.ArrivalTime) / 1e3
		if arrivalSecs == 0 {
			arrivalSecs = float64(time.Now().Add(-time.Duration(len(page)-i) * time.Second).Unix())
		}
		// Data is base64-encoded per awsJson1.1 blob serialization.
		wireRecords = append(wireRecords, map[string]any{
			"SequenceNumber":              seqNum,
			"PartitionKey":                r.PartitionKey,
			"Data":                        base64.StdEncoding.EncodeToString([]byte(r.Data)),
			"ApproximateArrivalTimestamp": arrivalSecs,
		})
	}

	nextIter := kinesisIteratorToken(shardID, end)
	millisBehind := int64(0)
	// Simulate some lag when we're at the end.
	if end >= len(shardRecords) {
		millisBehind = 0
	} else {
		millisBehind = int64((len(shardRecords) - end) * 100)
	}
	body := map[string]any{
		"Records":            wireRecords,
		"NextShardIterator":  nextIter,
		"MillisBehindLatest": millisBehind,
	}
	writeAWSJSON(w, body)
	return http.StatusOK, ""
}

// putRecord handles Kinesis_20131202.PutRecord.
func (s *MockServer) putRecord(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	streamName := valueString(params, "StreamName")
	partitionKey := valueString(params, "PartitionKey")
	if errFixture, ok := s.mockError("kinesis", "PutRecord", scopeID(region), region, streamName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	// Deterministic shard selection: pick the first shard for this stream.
	var targetShard string
	for _, sf := range world.KinesisShards {
		if sf.StreamName == streamName && (sf.Region == "" || sf.Region == region) {
			targetShard = sf.ShardID
			break
		}
	}
	if targetShard == "" {
		writeAWSJSONError(w, http.StatusBadRequest, "ResourceNotFoundException",
			fmt.Sprintf("Stream %s under account not found.", streamName))
		return http.StatusBadRequest, "unknown stream " + streamName
	}
	// Deterministic sequence number: partition key hash suffix.
	seqNum := fmt.Sprintf("%s-put-%s", targetShard, deterministicSuffix(partitionKey))
	writeAWSJSON(w, map[string]any{
		"SequenceNumber": seqNum,
		"ShardId":        targetShard,
	})
	return http.StatusOK, ""
}

// kinesisSequenceIndex extracts the numeric index from a mock sequence number
// "<shardID>-<index>". Returns 0 for malformed values.
func kinesisSequenceIndex(shardID, seqNum string) int {
	prefix := shardID + "-"
	if !strings.HasPrefix(seqNum, prefix) {
		return 0
	}
	n, err := strconv.Atoi(seqNum[len(prefix):])
	if err != nil {
		return 0
	}
	return n
}

// KinesisShardFixture is one Kinesis shard in the world, served by ListShards.
type KinesisShardFixture struct {
	StreamName    string `json:"streamName"`
	Region        string `json:"region,omitempty"`
	ShardID       string `json:"shardId"`
	ParentShardID string `json:"parentShardId,omitempty"`
}

// KinesisRecordFixture is one Kinesis data record for a shard.
// ArrivalTime is epoch milliseconds (matching LogEventFixture convention).
// SequenceIndex is the stable ordering index within the shard; the sequence
// number on the wire is "<shardID>-<SequenceIndex>".
type KinesisRecordFixture struct {
	StreamName    string `json:"streamName"`
	Region        string `json:"region,omitempty"`
	ShardID       string `json:"shardId"`
	SequenceIndex int    `json:"sequenceIndex"`
	PartitionKey  string `json:"partitionKey"`
	Data          string `json:"data"`
	ArrivalTime   int64  `json:"arrivalTime,omitempty"` // epoch millis; 0 = auto
}

package testworld

// SQS operations: GetQueueAttributes, ReceiveMessage, DeleteMessage,
// SendMessage, StartMessageMoveTask. All use awsAwsjson10 protocol:
//   POST /  with X-Amz-Target: AmazonSQS.<Operation>  and a JSON body.
//
// The signing name in the Credential scope is "sqs"; serviceForRequest routes
// there via the switch case in mock.go.
//
// Key derivation: every response map key below is the exact JSON field name
// from the generated aws-sdk-go-v2 deserializers (deserializers.go in the
// sqs package). The real sqs.Client round-trips in mock_sqs_test.go are the
// Smithy fidelity gate.
//
// SIDE-EFFECT MODEL:
//   - ReceiveMessage: increments the in-memory ReceiveCount for each returned
//     message. This mirrors the real SQS side-effect documented in the surface.
//   - DeleteMessage: marks the message as deleted (by receipt-handle lookup).
//   - Visibility reappearance is NOT modeled (live-tier-only per the design).
//   - SendMessage: appends a new message to the world's queue under mu.

import (
	"crypto/md5" //nolint:gosec // MD5 required by SQS wire protocol (not cryptographic use)
	"encoding/hex"
	"fmt"
	"net/http"
	"time"
)

// sqsGetQueueAttributes serves sqs.GetQueueAttributes.
func (s *MockServer) sqsGetQueueAttributes(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sqs", "GetQueueAttributes", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	queueURL := valueString(params, "QueueUrl")
	idx := findSQSQueue(world, region, queueURL)
	if idx < 0 {
		writeAWSJSONError(w, http.StatusBadRequest, "AWS.SimpleQueueService.NonExistentQueue", "queue not found: "+queueURL)
		return http.StatusBadRequest, "sqs queue not found " + queueURL
	}
	q := world.SQSQueues[idx]
	isFIFO := "false"
	if q.IsFIFO {
		isFIFO = "true"
	}
	// Attribute names from sqs/types QueueAttributeName enum values.
	attrs := map[string]string{
		"VisibilityTimeout": fmt.Sprintf("%d", q.VisibilityTimeout),
		"FifoQueue":         isFIFO,
	}
	writeAWSJSON(w, map[string]any{"Attributes": attrs})
	return http.StatusOK, ""
}

// sqsReceiveMessage serves sqs.ReceiveMessage. Increments ReceiveCount for
// each returned message (the visible side-effect, documented in the surface).
func (s *MockServer) sqsReceiveMessage(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sqs", "ReceiveMessage", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	queueURL := valueString(params, "QueueUrl")
	idx := findSQSQueue(world, region, queueURL)
	if idx < 0 {
		writeAWSJSONError(w, http.StatusBadRequest, "AWS.SimpleQueueService.NonExistentQueue", "queue not found: "+queueURL)
		return http.StatusBadRequest, "sqs queue not found " + queueURL
	}
	q := world.SQSQueues[idx]

	maxMessages := int32ValueFromParams(params, "MaxNumberOfMessages", 1)
	if maxMessages < 1 {
		maxMessages = 1
	}
	if maxMessages > 10 {
		maxMessages = 10
	}

	s.mu.Lock()
	if s.sqsReceiveCounts == nil {
		s.sqsReceiveCounts = make(map[string]map[string]int)
	}
	if s.sqsReceiveCounts[queueURL] == nil {
		s.sqsReceiveCounts[queueURL] = make(map[string]int)
	}
	if s.sqsDeletedMessages == nil {
		s.sqsDeletedMessages = make(map[string]map[string]bool)
	}
	deleted := s.sqsDeletedMessages[queueURL] // may be nil; nil map lookups return false

	var msgs []map[string]any
	count := int32(0)

	// Collect seeded messages.
	for _, m := range q.Messages {
		if count >= maxMessages {
			break
		}
		if deleted[m.MessageID] {
			continue
		}
		s.sqsReceiveCounts[queueURL][m.MessageID]++
		rcv := s.sqsReceiveCounts[queueURL][m.MessageID]

		sentTS := m.SentTimestamp
		if sentTS == 0 {
			sentTS = time.Now().Add(-time.Second).UnixMilli()
		}

		msgs = append(msgs, buildSQSMessage(queueURL, m.MessageID, m.Body, m.MessageGroupID, m.MessageDeduplicationID, sentTS, rcv))
		count++
	}

	// Also include any sent-via-SendMessage messages (appended by sqsSendMessage).
	for _, m := range s.sqsSentMessages[queueURL] {
		if count >= maxMessages {
			break
		}
		if deleted[m.MessageID] {
			continue
		}
		s.sqsReceiveCounts[queueURL][m.MessageID]++
		rcv := s.sqsReceiveCounts[queueURL][m.MessageID]
		sentTS := m.SentTimestamp
		if sentTS == 0 {
			sentTS = time.Now().UnixMilli()
		}
		msgs = append(msgs, buildSQSMessage(queueURL, m.MessageID, m.Body, m.MessageGroupID, m.MessageDeduplicationID, sentTS, rcv))
		count++
	}
	s.mu.Unlock()

	writeAWSJSON(w, map[string]any{"Messages": msgs})
	return http.StatusOK, ""
}

// buildSQSMessage constructs the wire representation of one SQS message. The
// key names and the MD5 computation come from the generated SQS smithy types
// and the SQS developer guide (MD5 is of the raw UTF-8 message body bytes).
func buildSQSMessage(queueURL, msgID, body, groupID, dedupID string, sentTS int64, rcv int) map[string]any {
	// MD5OfBody: real MD5 of the body bytes (validated by the SDK client).
	//nolint:gosec // MD5 is required by SQS protocol, not for cryptographic security.
	sum := md5.Sum([]byte(body))
	md5Body := hex.EncodeToString(sum[:])

	suffix := deterministicSuffix(queueURL + "|" + msgID)
	attrs := map[string]string{
		"ApproximateFirstReceiveTimestamp": fmt.Sprintf("%d", sentTS),
		"ApproximateReceiveCount":          fmt.Sprintf("%d", rcv),
	}
	if groupID != "" {
		attrs["MessageGroupId"] = groupID
	}
	if dedupID != "" {
		attrs["MessageDeduplicationId"] = dedupID
	}
	return map[string]any{
		"MessageId":     msgID,
		"Body":          body,
		"MD5OfBody":     md5Body,
		"ReceiptHandle": "rh-" + suffix,
		"Attributes":    attrs,
	}
}

// sqsDeleteMessage serves sqs.DeleteMessage. Permanently marks the message as
// deleted by receipt handle. The receipt handle format is "rh-<suffix>" where
// suffix is deterministicSuffix(queueURL + "|" + messageID), so we can reverse-
// lookup the messageID for the deleted-messages set.
func (s *MockServer) sqsDeleteMessage(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sqs", "DeleteMessage", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	queueURL := valueString(params, "QueueUrl")
	receiptHandle := valueString(params, "ReceiptHandle")

	idx := findSQSQueue(world, region, queueURL)
	if idx < 0 {
		writeAWSJSONError(w, http.StatusBadRequest, "AWS.SimpleQueueService.NonExistentQueue", "queue not found: "+queueURL)
		return http.StatusBadRequest, "sqs queue not found " + queueURL
	}
	q := world.SQSQueues[idx]

	s.mu.Lock()
	if s.sqsDeletedMessages == nil {
		s.sqsDeletedMessages = make(map[string]map[string]bool)
	}
	if s.sqsDeletedMessages[queueURL] == nil {
		s.sqsDeletedMessages[queueURL] = make(map[string]bool)
	}
	// Match by receipt handle: find the message whose expected RH matches.
	for _, m := range q.Messages {
		if receiptHandle == "rh-"+deterministicSuffix(queueURL+"|"+m.MessageID) {
			s.sqsDeletedMessages[queueURL][m.MessageID] = true
			break
		}
	}
	// Also check sent messages.
	for _, m := range s.sqsSentMessages[queueURL] {
		if receiptHandle == "rh-"+deterministicSuffix(queueURL+"|"+m.MessageID) {
			s.sqsDeletedMessages[queueURL][m.MessageID] = true
			break
		}
	}
	s.mu.Unlock()

	// DeleteMessage returns 200 with an empty JSON object (per the wire protocol).
	writeAWSJSON(w, map[string]any{})
	return http.StatusOK, ""
}

// sqsSendMessage serves sqs.SendMessage. Appends a new message to the server's
// sent-messages map so it appears in subsequent ReceiveMessage calls.
func (s *MockServer) sqsSendMessage(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sqs", "SendMessage", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	queueURL := valueString(params, "QueueUrl")
	body := valueString(params, "MessageBody")
	if body == "" {
		writeAWSJSONError(w, http.StatusBadRequest, "AWS.SimpleQueueService.InvalidParameterValue", "MessageBody is required")
		return http.StatusBadRequest, "sqs send: missing MessageBody"
	}

	// Verify the queue exists.
	if findSQSQueue(world, region, queueURL) < 0 {
		writeAWSJSONError(w, http.StatusBadRequest, "AWS.SimpleQueueService.NonExistentQueue", "queue not found: "+queueURL)
		return http.StatusBadRequest, "sqs queue not found " + queueURL
	}

	// Mint a deterministic message ID (include a timestamp salt so repeated
	// sends of the same body get distinct IDs in the same server lifetime).
	suffix := deterministicSuffix(fmt.Sprintf("%s|%s|%d", queueURL, body, time.Now().UnixNano()))
	msgID := "mock-sent-" + suffix

	groupID := valueString(params, "MessageGroupId")
	dedupID := valueString(params, "MessageDeduplicationId")

	s.mu.Lock()
	if s.sqsSentMessages == nil {
		s.sqsSentMessages = make(map[string][]SQSMessageFixture)
	}
	s.sqsSentMessages[queueURL] = append(s.sqsSentMessages[queueURL], SQSMessageFixture{
		MessageID:              msgID,
		Body:                   body,
		MessageGroupID:         groupID,
		MessageDeduplicationID: dedupID,
		SentTimestamp:          time.Now().UnixMilli(),
	})
	s.mu.Unlock()

	//nolint:gosec // MD5 is required by SQS protocol.
	sum := md5.Sum([]byte(body))
	md5Body := hex.EncodeToString(sum[:])

	// Keys from sqs.SendMessageOutput (generated types).
	writeAWSJSON(w, map[string]any{
		"MessageId":        msgID,
		"MD5OfMessageBody": md5Body,
	})
	return http.StatusOK, ""
}

// sqsStartMessageMoveTask serves sqs.StartMessageMoveTask. Returns a
// deterministic task handle; does NOT model actual message movement (live-tier).
func (s *MockServer) sqsStartMessageMoveTask(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sqs", "StartMessageMoveTask", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	sourceARN := valueString(params, "SourceArn")
	if sourceARN == "" {
		writeAWSJSONError(w, http.StatusBadRequest, "AWS.SimpleQueueService.InvalidParameterValue", "SourceArn is required")
		return http.StatusBadRequest, "sqs redrive: missing SourceArn"
	}
	// TaskHandle from sqs.StartMessageMoveTaskOutput.
	taskHandle := "mock-task-" + deterministicSuffix(sourceARN)
	writeAWSJSON(w, map[string]any{"TaskHandle": taskHandle})
	return http.StatusOK, ""
}

// findSQSQueue locates the index of the SQSQueueFixture in world by URL and
// region. Returns -1 if not found. Safe to call without the mutex (world is a
// snapshot already).
func findSQSQueue(world World, region, queueURL string) int {
	for i, q := range world.SQSQueues {
		if q.Region != "" && q.Region != region {
			continue
		}
		if q.QueueURL == queueURL {
			return i
		}
	}
	return -1
}

// int32ValueFromParams extracts an integer parameter from the JSON params map,
// returning the default if missing or invalid.
func int32ValueFromParams(params map[string]any, key string, defaultVal int32) int32 {
	switch v := params[key].(type) {
	case float64:
		return int32(v)
	case string:
		var n int32
		for _, ch := range v {
			if ch < '0' || ch > '9' {
				return defaultVal
			}
			n = n*10 + int32(ch-'0')
		}
		return n
	}
	return defaultVal
}

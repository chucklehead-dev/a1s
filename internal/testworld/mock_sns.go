package testworld

// SNS operations: Publish, GetTopicAttributes. SNS uses the awsAwsquery
// protocol (form-encoded POST body with Action= parameter, XML responses) —
// the same wire format as STS and CloudFormation, NOT the JSON used by SQS.
//
// Signing name in the Credential scope is "sns"; serviceForRequest routes
// there via the switch case in mock.go.
//
// Key derivation: every XML element name below matches the exact wire format
// from the aws-sdk-go-v2 SNS deserializers. The real sns.Client round-trips
// in mock_sns_test.go are the Smithy fidelity gate.
//
// SIDE-EFFECT MODEL:
//   - Publish: appends a record to snsPublishedMessages[topicARN] (guarded by
//     mu) so tests can assert the exact payload that was sent.
//   - GetTopicAttributes: reads the fixture's DisplayName and
//     SubscriptionsConfirmed; pure read.
//
// FIFO topics (ARN suffix ".fifo") require a non-empty MessageGroupId; the
// mock returns InvalidParameter when it is missing, mirroring the real SNS
// service behaviour.

import (
	"fmt"
	"net/http"
	"strings"
)

// snsPublishedMessage is the mutable record appended on each Publish call.
type snsPublishedMessage struct {
	TopicARN        string
	Message         string
	Subject         string
	MessageGroupID  string
	DeduplicationID string
	MessageID       string
}

// snsPublish serves sns.Publish. Returns a deterministic MessageId.
func (s *MockServer) snsPublish(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sns", "Publish", scopeID(region), region, ""); ok {
		writeAWSErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	topicARN := valueString(params, "TopicArn")
	if topicARN == "" {
		writeAWSErrorXML(w, http.StatusBadRequest, "InvalidParameter", "TopicArn is required")
		return http.StatusBadRequest, "sns publish: missing TopicArn"
	}
	message := valueString(params, "Message")
	if message == "" {
		writeAWSErrorXML(w, http.StatusBadRequest, "InvalidParameter", "Message is required")
		return http.StatusBadRequest, "sns publish: missing Message"
	}

	// FIFO topics require MessageGroupId.
	if strings.HasSuffix(topicARN, ".fifo") {
		groupID := valueString(params, "MessageGroupId")
		if groupID == "" {
			writeAWSErrorXML(w, http.StatusBadRequest, "InvalidParameter", "MessageGroupId is required for FIFO topics")
			return http.StatusBadRequest, "sns publish: FIFO requires MessageGroupId"
		}
	}

	// Verify the topic exists in this region.
	idx := findSNSTopic(world, region, topicARN)
	if idx < 0 {
		writeAWSErrorXML(w, http.StatusBadRequest, "NotFound", "topic not found: "+topicARN)
		return http.StatusBadRequest, "sns topic not found " + topicARN
	}

	subject := valueString(params, "Subject")
	groupID := valueString(params, "MessageGroupId")
	dedupID := valueString(params, "MessageDeduplicationId")

	// Mint a deterministic MessageId from the topic ARN + message content.
	suffix := deterministicSuffix(fmt.Sprintf("%s|%s", topicARN, message))
	msgID := "mock-msg-" + suffix

	s.mu.Lock()
	if s.snsPublishedMessages == nil {
		s.snsPublishedMessages = make(map[string][]snsPublishedMessage)
	}
	s.snsPublishedMessages[topicARN] = append(s.snsPublishedMessages[topicARN], snsPublishedMessage{
		TopicARN:        topicARN,
		Message:         message,
		Subject:         subject,
		MessageGroupID:  groupID,
		DeduplicationID: dedupID,
		MessageID:       msgID,
	})
	s.mu.Unlock()

	body := fmt.Sprintf(
		`<PublishResponse xmlns="https://sns.amazonaws.com/doc/2010-03-31/"><PublishResult><MessageId>%s</MessageId></PublishResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></PublishResponse>`,
		xmlEscape(msgID),
	)
	writeXML(w, body)
	return http.StatusOK, ""
}

// snsGetTopicAttributes serves sns.GetTopicAttributes. Returns DisplayName,
// SubscriptionsConfirmed, and the TopicArn itself as the real SNS service does.
func (s *MockServer) snsGetTopicAttributes(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("sns", "GetTopicAttributes", scopeID(region), region, ""); ok {
		writeAWSErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	topicARN := valueString(params, "TopicArn")
	if topicARN == "" {
		writeAWSErrorXML(w, http.StatusBadRequest, "InvalidParameter", "TopicArn is required")
		return http.StatusBadRequest, "sns GetTopicAttributes: missing TopicArn"
	}

	idx := findSNSTopic(world, region, topicARN)
	if idx < 0 {
		writeAWSErrorXML(w, http.StatusBadRequest, "NotFound", "topic not found: "+topicARN)
		return http.StatusBadRequest, "sns topic not found " + topicARN
	}
	t := world.SNSTopics[idx]

	displayName := t.DisplayName
	if displayName == "" {
		// Fall back to the last path segment of the ARN.
		parts := strings.Split(topicARN, ":")
		if len(parts) > 0 {
			displayName = parts[len(parts)-1]
		}
	}

	// Build the Attributes map as key/value XML entries.
	attrPairs := []struct{ K, V string }{
		{"TopicArn", topicARN},
		{"DisplayName", displayName},
		{"SubscriptionsConfirmed", fmt.Sprintf("%d", t.SubscriptionsConfirmed)},
	}
	var entries strings.Builder
	for _, kv := range attrPairs {
		entries.WriteString(fmt.Sprintf(
			"<entry><key>%s</key><value>%s</value></entry>",
			xmlEscape(kv.K), xmlEscape(kv.V),
		))
	}

	body := fmt.Sprintf(
		`<GetTopicAttributesResponse xmlns="https://sns.amazonaws.com/doc/2010-03-31/"><GetTopicAttributesResult><Attributes>%s</Attributes></GetTopicAttributesResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></GetTopicAttributesResponse>`,
		entries.String(),
	)
	writeXML(w, body)
	return http.StatusOK, ""
}

// findSNSTopic locates the index of the SNSTopicFixture in world by ARN and
// region. Returns -1 if not found.
func findSNSTopic(world World, region, topicARN string) int {
	for i, t := range world.SNSTopics {
		if t.Region != "" && t.Region != region {
			continue
		}
		if t.TopicARN == topicARN {
			return i
		}
	}
	return -1
}

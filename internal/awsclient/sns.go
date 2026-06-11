package awsclient

// SNS publish seam: the operations the svc/sns cluster issues.
// Interface is narrow — only what the publish flow and subscriber-count
// lookup need. Keys and shapes derive from the generated aws-sdk-go-v2 types;
// the Smithy fidelity gate is the real-sns-client round-trips in
// internal/testworld/mock_sns_test.go.
//
// SNS uses the awsQuery protocol (HTTP POST, form-encoded body, Action=...).
// The signing name is "sns".

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	snssdk "github.com/aws/aws-sdk-go-v2/service/sns"
)

// SNSPublisher publishes a message to an SNS topic.
type SNSPublisher interface {
	// Publish sends message to the topic identified by topicARN.
	// subject is optional (empty = omitted from the call).
	// messageGroupID is required for FIFO topics (.fifo suffix); empty for
	// standard topics. deduplicationID is optional for FIFO (empty = omit).
	// Returns the MessageId assigned by SNS.
	Publish(ctx context.Context, topicARN, message, subject, messageGroupID, deduplicationID string) (string, error)
}

// SNSTopicAttributer fetches topic attributes, used to retrieve the
// approximate subscriber count shown on the confirm step.
type SNSTopicAttributer interface {
	// GetTopicAttributes returns selected attributes for topicARN.
	GetTopicAttributes(ctx context.Context, topicARN string) (SNSTopicAttributes, error)
}

// SNSTopicAttributes carries the attributes from GetTopicAttributes that the
// SNS publish confirm step displays.
type SNSTopicAttributes struct {
	// SubscriptionsConfirmed is the approximate confirmed-subscription count.
	SubscriptionsConfirmed int
	// DisplayName is the topic's human-friendly display name (may be empty).
	DisplayName string
}

// SNSClient is the production adapter implementing SNSPublisher and
// SNSTopicAttributer. It wraps *snssdk.Client (the generated SDK client) and
// translates between the domain types above and the generated SDK structs.
type SNSClient struct{ SNS *snssdk.Client }

var _ SNSPublisher = SNSClient{}
var _ SNSTopicAttributer = SNSClient{}

func (c SNSClient) Publish(ctx context.Context, topicARN, message, subject, messageGroupID, deduplicationID string) (string, error) {
	in := &snssdk.PublishInput{
		TopicArn: aws.String(topicARN),
		Message:  aws.String(message),
	}
	if subject != "" {
		in.Subject = aws.String(subject)
	}
	if messageGroupID != "" {
		in.MessageGroupId = aws.String(messageGroupID)
	}
	if deduplicationID != "" {
		in.MessageDeduplicationId = aws.String(deduplicationID)
	}
	out, err := c.SNS.Publish(ctx, in)
	if err != nil {
		return "", err
	}
	return aws.ToString(out.MessageId), nil
}

func (c SNSClient) GetTopicAttributes(ctx context.Context, topicARN string) (SNSTopicAttributes, error) {
	out, err := c.SNS.GetTopicAttributes(ctx, &snssdk.GetTopicAttributesInput{
		TopicArn: aws.String(topicARN),
	})
	if err != nil {
		return SNSTopicAttributes{}, err
	}
	attrs := SNSTopicAttributes{}
	if v, ok := out.Attributes["DisplayName"]; ok {
		attrs.DisplayName = v
	}
	if v, ok := out.Attributes["SubscriptionsConfirmed"]; ok {
		var n int
		for _, ch := range v {
			if ch >= '0' && ch <= '9' {
				n = n*10 + int(ch-'0')
			}
		}
		attrs.SubscriptionsConfirmed = n
	}
	return attrs, nil
}

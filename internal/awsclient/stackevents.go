package awsclient

// CloudFormation stack-events seam: DescribeStackEvents for one stack, the
// read behind the stack-events stream source (enter on an
// AWS::CloudFormation::Stack row). All aws-sdk-go-v2 usage stays here per
// the layering rules in docs/ARCHITECTURE.md.
//
// DescribeStackEvents carries no time-window parameters — it is newest-first
// and token-paged only — so the stream source applies the pane window
// client-side and stops chaining once a page falls behind the window start.

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
)

// StackEvent is one CloudFormation stack event row.
type StackEvent struct {
	EventID           string
	StackName         string
	LogicalResourceID string
	ResourceType      string
	ResourceStatus    string
	StatusReason      string
	Timestamp         time.Time
}

// StackEventsPage is one DescribeStackEvents page, newest first. A nil
// NextToken means the stack's event history has been fully read.
type StackEventsPage struct {
	Events    []StackEvent
	NextToken *string
}

// StackEventsLister reads one stack's event history, continuing from
// nextToken (nil = the newest page).
type StackEventsLister interface {
	DescribeStackEvents(ctx context.Context, stackName string, nextToken *string) (StackEventsPage, error)
}

// CFNStackEventsLister is the production StackEventsLister over a
// CloudFormation client.
type CFNStackEventsLister struct{ CFN *cloudformation.Client }

func (l CFNStackEventsLister) DescribeStackEvents(ctx context.Context, stackName string, nextToken *string) (StackEventsPage, error) {
	out, err := l.CFN.DescribeStackEvents(ctx, &cloudformation.DescribeStackEventsInput{
		StackName: aws.String(stackName),
		NextToken: nextToken,
	})
	if err != nil {
		return StackEventsPage{}, fmt.Errorf("describe stack events for %s: %w", stackName, err)
	}
	page := StackEventsPage{
		Events:    make([]StackEvent, 0, len(out.StackEvents)),
		NextToken: out.NextToken,
	}
	for _, e := range out.StackEvents {
		page.Events = append(page.Events, StackEvent{
			EventID:           aws.ToString(e.EventId),
			StackName:         aws.ToString(e.StackName),
			LogicalResourceID: aws.ToString(e.LogicalResourceId),
			ResourceType:      aws.ToString(e.ResourceType),
			ResourceStatus:    string(e.ResourceStatus),
			StatusReason:      aws.ToString(e.ResourceStatusReason),
			Timestamp:         aws.ToTime(e.Timestamp).UTC(),
		})
	}
	return page, nil
}

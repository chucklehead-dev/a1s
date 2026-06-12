package awsclient

// CloudWatch alarms seam: DescribeAlarmHistory (alarm state-transition
// history for the :alarms stream source) and DescribeAlarms filtered to
// StateValue=ALARM (the ALARM-count status badge). All aws-sdk-go-v2 usage
// stays here per the layering rules in docs/ARCHITECTURE.md.
//
// The cloudwatch SDK is pinned to v1.52.0 (awsQuery/XML wire protocol) —
// see metrics.go for the rationale. NOTE for the testworld mock: the
// CloudWatch alarms API signs with SigV4 signing name "monitoring", the
// same credential-scope token GetMetricData already routes on.

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

// AlarmHistoryItem is one alarm-history row (a StateUpdate transition).
// DataJSON is the raw HistoryData document for the detail peek.
type AlarmHistoryItem struct {
	AlarmName string
	Timestamp time.Time
	Summary   string
	DataJSON  string
}

// AlarmHistoryPage is one DescribeAlarmHistory page. A nil NextToken means
// the window has been fully read.
type AlarmHistoryPage struct {
	Items     []AlarmHistoryItem
	NextToken *string
}

// AlarmHistoryQuery selects alarm history: a bounded time window and
// token-paged continuation. Only StateUpdate items are requested — the
// stream source shows state transitions, not config edits or actions.
type AlarmHistoryQuery struct {
	Start, End time.Time
	NextToken  *string
	Limit      int
}

// AlarmHistoryLister reads alarm state-transition history for one region.
type AlarmHistoryLister interface {
	DescribeAlarmHistory(ctx context.Context, q AlarmHistoryQuery) (AlarmHistoryPage, error)
}

// AlarmCounter counts the alarms currently in ALARM state in one region
// (metric + composite alarms), for the status badge.
type AlarmCounter interface {
	AlarmsInAlarm(ctx context.Context) (int, error)
}

// alarmCountPageCap bounds the DescribeAlarms page chain so a pathological
// region cannot stall the watch poll; the badge is a count, not an audit.
const alarmCountPageCap = 10

// CWAlarmsClient is the production AlarmHistoryLister + AlarmCounter over a
// CloudWatch client.
type CWAlarmsClient struct{ CW *cloudwatch.Client }

func (c CWAlarmsClient) DescribeAlarmHistory(ctx context.Context, q AlarmHistoryQuery) (AlarmHistoryPage, error) {
	input := &cloudwatch.DescribeAlarmHistoryInput{
		StartDate:       aws.Time(q.Start),
		EndDate:         aws.Time(q.End),
		HistoryItemType: cwtypes.HistoryItemTypeStateUpdate,
		NextToken:       q.NextToken,
	}
	if q.Limit > 0 {
		input.MaxRecords = aws.Int32(int32(q.Limit)) //nolint:gosec // page sizes are small positive ints
	}
	out, err := c.CW.DescribeAlarmHistory(ctx, input)
	if err != nil {
		return AlarmHistoryPage{}, fmt.Errorf("describe alarm history: %w", err)
	}
	page := AlarmHistoryPage{
		Items:     make([]AlarmHistoryItem, 0, len(out.AlarmHistoryItems)),
		NextToken: out.NextToken,
	}
	for _, item := range out.AlarmHistoryItems {
		page.Items = append(page.Items, AlarmHistoryItem{
			AlarmName: aws.ToString(item.AlarmName),
			Timestamp: aws.ToTime(item.Timestamp).UTC(),
			Summary:   aws.ToString(item.HistorySummary),
			DataJSON:  aws.ToString(item.HistoryData),
		})
	}
	return page, nil
}

// AlarmsInAlarm pages DescribeAlarms(StateValue=ALARM) and counts metric and
// composite alarms, capped at alarmCountPageCap pages.
func (c CWAlarmsClient) AlarmsInAlarm(ctx context.Context) (int, error) {
	count := 0
	var token *string
	for page := 0; page < alarmCountPageCap; page++ {
		out, err := c.CW.DescribeAlarms(ctx, &cloudwatch.DescribeAlarmsInput{
			StateValue: cwtypes.StateValueAlarm,
			NextToken:  token,
		})
		if err != nil {
			return 0, fmt.Errorf("describe alarms: %w", err)
		}
		count += len(out.MetricAlarms) + len(out.CompositeAlarms)
		if out.NextToken == nil {
			return count, nil
		}
		token = out.NextToken
	}
	return count, nil
}

package streams

// AlarmsSource is the streams.Source adapter for CloudWatch alarm history:
// the :alarms command feeds the active scope's DescribeAlarmHistory
// StateUpdate items (alarm state transitions) into the shared event-stream
// pane, one source per member region (composed for groups, like :changes).
//
// Design notes:
//   - Poll-only, like the trail source: alarm history is a record, not a
//     live feed; CanFollow is false.
//   - DescribeAlarmHistory is genuinely window-bounded (StartDate/EndDate)
//     and token-paged, so Fetch maps the pane Window straight onto the API.
//   - Each item maps to a StreamEvent:
//       ID        = "<alarm>|<RFC3339Nano timestamp>" (the API carries no
//                   item id; the pair is unique per transition and stable
//                   across overlapping reads, so MergeEvents deduplicates)
//       Timestamp = item Timestamp
//       Kind      = KindAlarms
//       Actor     = alarm name (the "Alarm" pane column)
//       Summary   = HistorySummary ("Alarm updated from OK to ALARM")
//       Detail    = the raw HistoryData JSON document for the peek.

import (
	"context"
	"time"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// AlarmsSource streams one region's alarm state-transition history into the
// shared event-stream pane.
type AlarmsSource struct {
	Lister awsclient.AlarmHistoryLister
	// PageSize bounds one Fetch call; 0 uses the service default.
	PageSize int
}

func (s AlarmsSource) CanFollow() bool { return false }

func (s AlarmsSource) Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	page, err := s.Lister.DescribeAlarmHistory(ctx, awsclient.AlarmHistoryQuery{
		Start:     window.Start,
		End:       window.End,
		NextToken: cursor,
		Limit:     s.PageSize,
	})
	if err != nil {
		return nil, nil, err
	}
	events := make([]StreamEvent, 0, len(page.Items))
	for _, item := range page.Items {
		events = append(events, alarmHistoryToStream(item))
	}
	return events, Cursor(page.NextToken), nil
}

// alarmHistoryToStream maps one history item onto the shared StreamEvent shape.
func alarmHistoryToStream(item awsclient.AlarmHistoryItem) StreamEvent {
	return StreamEvent{
		ID:        item.AlarmName + "|" + item.Timestamp.Format(time.RFC3339Nano),
		Timestamp: item.Timestamp,
		Kind:      KindAlarms,
		Actor:     item.AlarmName,
		Summary:   item.Summary,
		Detail:    item.DataJSON,
	}
}

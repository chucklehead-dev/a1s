package testworld

// CloudWatch alarms: DescribeAlarms (StateValue-filtered listing for the
// ALARM-count badge) and DescribeAlarmHistory (StateUpdate items for the
// :alarms stream source). CloudWatch speaks awsQuery — POST form request,
// XML response — under SigV4 signing name "monitoring", the same envelope
// GetMetricData already uses (see mock_metrics.go and the v1.52.0 pin note).
//
// Every response element derives from the generated cloudwatch/types structs
// (MetricAlarm, AlarmHistoryItem); the real cloudwatch.Client round-trips in
// mock_alarms_test.go are the Smithy fidelity gate.

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	smithytime "github.com/aws/smithy-go/time"
)

// AlarmFixture seeds one CloudWatch alarm. StateValue mirrors the generated
// cloudwatch/types.StateValue enum strings (OK, ALARM, INSUFFICIENT_DATA).
// History items are the alarm's StateUpdate transitions, served by
// DescribeAlarmHistory.
type AlarmFixture struct {
	Region      string `json:"region"`
	AlarmName   string `json:"alarmName"`
	StateValue  string `json:"stateValue"`
	StateReason string `json:"stateReason,omitempty"`
	MetricName  string `json:"metricName,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	// StateUpdated is epoch milliseconds; 0 uses generation time.
	StateUpdated int64                 `json:"stateUpdated,omitempty"`
	History      []AlarmHistoryFixture `json:"history,omitempty"`
}

// AlarmHistoryFixture is one StateUpdate history item on an alarm fixture.
// Timestamp is epoch milliseconds; Data is the raw HistoryData JSON document.
type AlarmHistoryFixture struct {
	Timestamp int64  `json:"timestamp"`
	Summary   string `json:"summary"`
	Data      string `json:"data,omitempty"`
}

// describeAlarms serves cloudwatch.DescribeAlarms: the region's alarm
// fixtures, optionally filtered by StateValue, name-sorted for determinism
// and token-paged by "alarms-<offset>".
func (s *MockServer) describeAlarms(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("cloudwatch", "DescribeAlarms", scopeID(region), region, ""); ok {
		writeAWSErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	stateFilter := valueString(params, "StateValue")
	matched := make([]AlarmFixture, 0, len(world.Alarms))
	for _, a := range world.Alarms {
		if a.Region != "" && a.Region != region {
			continue
		}
		if stateFilter != "" && a.StateValue != stateFilter {
			continue
		}
		matched = append(matched, a)
	}
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].AlarmName < matched[j].AlarmName })

	offset, ok := pageOffset(valueString(params, "NextToken"), "alarms-", len(matched))
	if !ok {
		writeAWSErrorXML(w, http.StatusBadRequest, "InvalidNextToken", "invalid NextToken")
		return http.StatusBadRequest, "invalid alarms NextToken"
	}
	limit := pageLimit(params, "MaxRecords")
	page, next := pageSlice(len(matched), offset, limit, "alarms-")

	var members strings.Builder
	for _, a := range matched[offset:page] {
		members.WriteString(metricAlarmXML(world, region, a))
	}
	nextElement := ""
	if next != "" {
		nextElement = "<NextToken>" + xmlEscape(next) + "</NextToken>"
	}
	body := fmt.Sprintf(`<DescribeAlarmsResponse xmlns="http://monitoring.amazonaws.com/doc/2010-08-01/"><DescribeAlarmsResult><MetricAlarms>%s</MetricAlarms><CompositeAlarms/>%s</DescribeAlarmsResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></DescribeAlarmsResponse>`,
		members.String(), nextElement)
	writeXML(w, body)
	return http.StatusOK, ""
}

// metricAlarmXML renders one MetricAlarms member. Element names derive from
// cloudwatch/types.MetricAlarm (AlarmName, AlarmArn, StateValue, StateReason,
// StateUpdatedTimestamp, MetricName, Namespace); timestamps serialize as
// ISO8601 per the awsQuery contract.
func metricAlarmXML(world World, region string, a AlarmFixture) string {
	updated := a.StateUpdated
	if updated == 0 {
		updated = time.Now().UnixMilli()
	}
	arn := fmt.Sprintf("arn:aws:cloudwatch:%s:%s:alarm:%s", region, firstAccount(world).ID, a.AlarmName)
	return fmt.Sprintf(`<member><AlarmName>%s</AlarmName><AlarmArn>%s</AlarmArn><StateValue>%s</StateValue><StateReason>%s</StateReason><StateUpdatedTimestamp>%s</StateUpdatedTimestamp><MetricName>%s</MetricName><Namespace>%s</Namespace></member>`,
		xmlEscape(a.AlarmName), xmlEscape(arn), xmlEscape(a.StateValue), xmlEscape(a.StateReason),
		smithytime.FormatDateTime(time.UnixMilli(updated).UTC()), xmlEscape(a.MetricName), xmlEscape(a.Namespace))
}

// describeAlarmHistory serves cloudwatch.DescribeAlarmHistory: every region
// alarm's StateUpdate items inside [StartDate, EndDate], newest first,
// token-paged by "alarmhist-<offset>". Only the StateUpdate item type is
// modeled (the only type the app requests); other item types yield an empty
// listing.
func (s *MockServer) describeAlarmHistory(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("cloudwatch", "DescribeAlarmHistory", scopeID(region), region, ""); ok {
		writeAWSErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	if itemType := valueString(params, "HistoryItemType"); itemType != "" && itemType != "StateUpdate" {
		writeXML(w, alarmHistoryXML(nil, ""))
		return http.StatusOK, ""
	}
	start, hasStart := metricTime(params, "StartDate")
	end, hasEnd := metricTime(params, "EndDate")
	type historyRow struct {
		alarm string
		item  AlarmHistoryFixture
	}
	matched := make([]historyRow, 0)
	for _, a := range world.Alarms {
		if a.Region != "" && a.Region != region {
			continue
		}
		for _, item := range a.History {
			ts := time.UnixMilli(item.Timestamp).UTC()
			if (hasStart && ts.Before(start)) || (hasEnd && ts.After(end)) {
				continue
			}
			matched = append(matched, historyRow{alarm: a.AlarmName, item: item})
		}
	}
	// Alarm history returns newest first; tie-break on name for determinism.
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].item.Timestamp != matched[j].item.Timestamp {
			return matched[i].item.Timestamp > matched[j].item.Timestamp
		}
		return matched[i].alarm < matched[j].alarm
	})

	offset, ok := pageOffset(valueString(params, "NextToken"), "alarmhist-", len(matched))
	if !ok {
		writeAWSErrorXML(w, http.StatusBadRequest, "InvalidNextToken", "invalid NextToken")
		return http.StatusBadRequest, "invalid alarm history NextToken"
	}
	limit := pageLimit(params, "MaxRecords")
	page, next := pageSlice(len(matched), offset, limit, "alarmhist-")

	var members strings.Builder
	for _, row := range matched[offset:page] {
		// Element names derive from cloudwatch/types.AlarmHistoryItem.
		members.WriteString(fmt.Sprintf(`<member><AlarmName>%s</AlarmName><AlarmType>MetricAlarm</AlarmType><Timestamp>%s</Timestamp><HistoryItemType>StateUpdate</HistoryItemType><HistorySummary>%s</HistorySummary><HistoryData>%s</HistoryData></member>`,
			xmlEscape(row.alarm),
			smithytime.FormatDateTime(time.UnixMilli(row.item.Timestamp).UTC()),
			xmlEscape(row.item.Summary), xmlEscape(row.item.Data)))
	}
	writeXML(w, alarmHistoryXML(&members, next))
	return http.StatusOK, ""
}

// alarmHistoryXML wraps the rendered members in the DescribeAlarmHistory
// response envelope. A nil members builder renders an empty listing.
func alarmHistoryXML(members *strings.Builder, next string) string {
	items := ""
	if members != nil {
		items = members.String()
	}
	nextElement := ""
	if next != "" {
		nextElement = "<NextToken>" + xmlEscape(next) + "</NextToken>"
	}
	return fmt.Sprintf(`<DescribeAlarmHistoryResponse xmlns="http://monitoring.amazonaws.com/doc/2010-08-01/"><DescribeAlarmHistoryResult><AlarmHistoryItems>%s</AlarmHistoryItems>%s</DescribeAlarmHistoryResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></DescribeAlarmHistoryResponse>`,
		items, nextElement)
}

// addAlarmFixtures seeds the deterministic alarm set for worlds generated
// with GenerateOptions.Alarms: two alarms in ALARM state and one OK, each
// with StateUpdate history stamped relative to generation time (the app
// queries window-bounded "recent" ranges against the wall clock). Oracle
// entries carry the ALARM-state names and the chronological history
// summaries per alarm.
func addAlarmFixtures(world *World) {
	if len(world.Regions) == 0 {
		return
	}
	region := world.Regions[0]
	now := time.Now().UTC()
	if world.Oracle.AlarmHistorySummaries == nil {
		world.Oracle.AlarmHistorySummaries = map[string][]string{}
	}
	seed := []struct {
		name, state, metric string
	}{
		{name: "high-cpu-prod", state: "ALARM", metric: "CPUUtilization"},
		{name: "queue-depth-prod", state: "ALARM", metric: "ApproximateNumberOfMessagesVisible"},
		{name: "latency-staging", state: "OK", metric: "Duration"},
	}
	for i, a := range seed {
		fixture := AlarmFixture{
			Region:       region,
			AlarmName:    a.name,
			StateValue:   a.state,
			StateReason:  fmt.Sprintf("Threshold Crossed: mock datapoint for %s", a.metric),
			MetricName:   a.metric,
			Namespace:    "AWS/Mock",
			StateUpdated: now.Add(-time.Duration(i+1) * time.Minute).UnixMilli(),
		}
		transitions := []string{"OK to ALARM", "ALARM to OK", "OK to ALARM"}
		if a.state == "OK" {
			transitions = []string{"OK to ALARM", "ALARM to OK"}
		}
		for j, transition := range transitions {
			ts := now.Add(-time.Duration(len(transitions)-j)*10*time.Minute - time.Duration(i)*time.Minute)
			summary := fmt.Sprintf("Alarm updated from %s", transition)
			fixture.History = append(fixture.History, AlarmHistoryFixture{
				Timestamp: ts.UnixMilli(),
				Summary:   summary,
				Data: mustJSON(map[string]any{
					"version":  "1.0",
					"oldState": map[string]any{"stateValue": strings.Fields(transition)[0]},
					"newState": map[string]any{
						"stateValue":  strings.Fields(transition)[2],
						"stateReason": fixture.StateReason,
					},
				}),
			})
			world.Oracle.AlarmHistorySummaries[a.name] = append(world.Oracle.AlarmHistorySummaries[a.name], summary)
		}
		world.Alarms = append(world.Alarms, fixture)
		if a.state == "ALARM" {
			world.Oracle.AlarmsInAlarm = append(world.Oracle.AlarmsInAlarm, a.name)
		}
	}
}

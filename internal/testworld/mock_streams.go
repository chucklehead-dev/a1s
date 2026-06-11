package testworld

// Event-stream operations: CloudWatch Logs FilterLogEvents and CloudTrail
// LookupEvents. Both speak awsJson1.1; the wire maps below are built
// explicitly because the two services disagree on key casing — CloudWatch
// Logs uses lowerCamel member names with epoch-millisecond timestamps,
// CloudTrail UpperCamel member names with epoch-second timestamps. Every key
// is derived from the generated SDK types (cloudwatchlogs/types
// FilteredLogEvent, cloudtrail/types Event, cloudtrail/types Resource); the
// real-SDK-client round-trips in mock_test.go are the fidelity gate.

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// streamPageSize is the default page size when the request carries no limit.
const streamPageSize = 50

// filterLogEvents serves logs.FilterLogEvents: fixture events for the
// requested group/region inside [startTime, endTime], oldest first,
// token-paged by "logs-<offset>".
func (s *MockServer) filterLogEvents(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	group := valueString(params, "logGroupName")
	if errFixture, ok := s.mockError("logs", "FilterLogEvents", scopeID(region), region, group); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	start, hasStart := valueInt64(params, "startTime")
	end, hasEnd := valueInt64(params, "endTime")
	// filterPattern divergence: the real service implements the full
	// CloudWatch filter-pattern syntax; the mock models it as plain
	// case-sensitive substring matching on the message, which covers the
	// app's grep-like use without reimplementing the pattern language.
	pattern := valueString(params, "filterPattern")
	matched := make([]LogEventFixture, 0, len(world.LogEvents))
	for _, e := range world.LogEvents {
		if e.LogGroup != group || (e.Region != "" && e.Region != region) {
			continue
		}
		// The wire contract: startTime inclusive, endTime exclusive.
		if (hasStart && e.Timestamp < start) || (hasEnd && e.Timestamp >= end) {
			continue
		}
		if pattern != "" && !strings.Contains(e.Message, pattern) {
			continue
		}
		matched = append(matched, e)
	}
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].Timestamp < matched[j].Timestamp })

	offset, ok := pageOffset(valueString(params, "nextToken"), "logs-", len(matched))
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidParameterException", "invalid nextToken")
		return http.StatusBadRequest, "invalid log nextToken"
	}
	limit := pageLimit(params, "limit")
	page, next := pageSlice(len(matched), offset, limit, "logs-")

	events := make([]map[string]any, 0, len(matched))
	for _, e := range matched[offset:page] {
		ingestion := e.IngestionTime
		if ingestion == 0 {
			ingestion = e.Timestamp
		}
		// Keys from cloudwatchlogs/types.FilteredLogEvent (lowerCamel on the
		// wire; Timestamp/IngestionTime serialize as epoch milliseconds).
		events = append(events, map[string]any{
			"logStreamName": e.Stream,
			"timestamp":     e.Timestamp,
			"ingestionTime": ingestion,
			"eventId":       e.EventID,
			"message":       e.Message,
		})
	}
	body := map[string]any{
		"events":             events,
		"searchedLogStreams": []any{},
	}
	if next != "" {
		body["nextToken"] = next
	}
	writeAWSJSON(w, body)
	return http.StatusOK, ""
}

// lookupTrailEvents serves cloudtrail.LookupEvents over the world's trail
// fixtures: region + window bounded, optionally filtered by the ResourceName
// lookup attribute, newest first (the event-history contract), token-paged
// by "trail-<offset>".
func (s *MockServer) lookupTrailEvents(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("cloudtrail", "LookupEvents", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	resourceName, ok := trailResourceNameAttribute(params)
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidLookupAttributesException", "only the ResourceName lookup attribute is modeled")
		return http.StatusBadRequest, "unsupported lookup attribute"
	}
	start, hasStart := valueInt64(params, "StartTime")
	end, hasEnd := valueInt64(params, "EndTime")
	matched := make([]TrailEventFixture, 0, len(world.TrailEvents))
	for _, e := range world.TrailEvents {
		if e.Region != "" && e.Region != region {
			continue
		}
		if (hasStart && e.EventTime < start) || (hasEnd && e.EventTime > end) {
			continue
		}
		if resourceName != "" && !trailEventReferences(e, resourceName) {
			continue
		}
		matched = append(matched, e)
	}
	// Event history returns newest first.
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].EventTime > matched[j].EventTime })

	offset, okTok := pageOffset(valueString(params, "NextToken"), "trail-", len(matched))
	if !okTok {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidNextTokenException", "invalid NextToken")
		return http.StatusBadRequest, "invalid trail NextToken"
	}
	limit := pageLimit(params, "MaxResults")
	page, next := pageSlice(len(matched), offset, limit, "trail-")

	events := make([]map[string]any, 0, len(matched))
	for _, e := range matched[offset:page] {
		resources := make([]map[string]any, 0, len(e.Resources))
		for _, r := range e.Resources {
			// Keys from cloudtrail/types.Resource (UpperCamel on the wire).
			resources = append(resources, map[string]any{
				"ResourceType": r.Type,
				"ResourceName": r.Name,
			})
		}
		// Keys from cloudtrail/types.Event; EventTime serializes as epoch
		// seconds for awsJson1.1 timestamps.
		events = append(events, map[string]any{
			"EventId":         e.EventID,
			"EventName":       e.EventName,
			"EventSource":     e.EventSource,
			"Username":        e.Username,
			"EventTime":       e.EventTime,
			"ReadOnly":        strconv.FormatBool(e.ReadOnly),
			"Resources":       resources,
			"CloudTrailEvent": e.CloudTrailEvent,
		})
	}
	body := map[string]any{"Events": events}
	if next != "" {
		body["NextToken"] = next
	}
	writeAWSJSON(w, body)
	return http.StatusOK, ""
}

// trailResourceNameAttribute extracts the ResourceName lookup attribute
// value ("" when no attributes were sent); ok=false for any other attribute
// key, which the mock deliberately does not model.
func trailResourceNameAttribute(params map[string]any) (string, bool) {
	raw, present := params["LookupAttributes"]
	if !present {
		return "", true
	}
	attrs, ok := raw.([]any)
	if !ok {
		return "", false
	}
	for _, a := range attrs {
		attr, ok := a.(map[string]any)
		if !ok {
			return "", false
		}
		if key, _ := attr["AttributeKey"].(string); key != "ResourceName" {
			return "", false
		}
		value, _ := attr["AttributeValue"].(string)
		return value, true
	}
	return "", true
}

func trailEventReferences(e TrailEventFixture, resourceName string) bool {
	for _, r := range e.Resources {
		if r.Name == resourceName {
			return true
		}
	}
	return false
}

// pageOffset decodes a "<prefix><offset>" continuation token; an empty token
// is offset 0. ok=false for malformed or out-of-range tokens.
func pageOffset(token, prefix string, total int) (int, bool) {
	if token == "" {
		return 0, true
	}
	rest, found := strings.CutPrefix(token, prefix)
	if !found {
		return 0, false
	}
	offset, err := strconv.Atoi(rest)
	if err != nil || offset < 0 || offset > total {
		return 0, false
	}
	return offset, true
}

// pageLimit reads a numeric page-size parameter, defaulting when absent.
func pageLimit(params map[string]any, key string) int {
	if v, ok := valueInt64(params, key); ok && v > 0 {
		return int(v)
	}
	return streamPageSize
}

// pageSlice computes one page's end index and the continuation token for the
// next page ("" when the page reaches the end).
func pageSlice(total, offset, limit int, prefix string) (end int, next string) {
	end = offset + limit
	if end >= total {
		return total, ""
	}
	return end, fmt.Sprintf("%s%d", prefix, end)
}

// valueInt64 reads a numeric request parameter (JSON numbers decode as
// float64; query-string params as strings).
func valueInt64(params map[string]any, key string) (int64, bool) {
	switch v := params[key].(type) {
	case float64:
		return int64(v), true
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

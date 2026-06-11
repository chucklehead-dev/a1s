package testworld

// Event-stream fixtures for generated worlds: per-resource CloudWatch log
// events and CloudTrail management events, attached to the demo and
// list-basic profiles' active type. Event content is deterministic; only
// the timestamps are stamped relative to generation time, because the app
// queries window-bounded "recent" ranges against the wall clock.

import (
	"fmt"
	"strings"
	"time"
)

// streamEventsPerResource is how many log events and trail events each
// active-type resource carries.
const (
	logEventsPerResource   = 4
	trailEventsPerResource = 2
)

// addStreamEvents appends log + trail fixtures (and their oracle entries)
// for every resource row of one (scope, region, type).
func addStreamEvents(world *World, typeName, scope, region string, details []Resource) {
	now := time.Now().UTC()
	if world.Oracle.LogMessagesByGroup == nil {
		world.Oracle.LogMessagesByGroup = map[string][]string{}
	}
	if world.Oracle.TrailEventNamesByResource == nil {
		world.Oracle.TrailEventNamesByResource = map[string][]string{}
	}
	for _, detail := range details {
		group := fixtureLogGroup(typeName, detail.Identifier)
		for i := 0; i < logEventsPerResource; i++ {
			ts := now.Add(-time.Duration(logEventsPerResource-i) * 2 * time.Minute)
			message := fmt.Sprintf("%s event %d: mock activity for %s", detail.Identifier, i+1, typeName)
			world.LogEvents = append(world.LogEvents, LogEventFixture{
				Scope:     scope,
				Region:    region,
				LogGroup:  group,
				Stream:    detail.Identifier + "/stream-1",
				EventID:   fmt.Sprintf("log-%s-%s-%02d", region, detail.Identifier, i+1),
				Timestamp: ts.UnixMilli(),
				Message:   message,
			})
			world.Oracle.LogMessagesByGroup[group] = append(world.Oracle.LogMessagesByGroup[group], message)
		}
		short := capitalizeASCII(shortTypeName(typeName))
		for i, action := range []string{"Create", "Update"}[:trailEventsPerResource] {
			eventName := action + short
			ts := now.Add(-time.Duration(trailEventsPerResource-i) * 10 * time.Minute)
			eventID := fmt.Sprintf("trail-%s-%s-%02d", region, detail.Identifier, i+1)
			world.TrailEvents = append(world.TrailEvents, TrailEventFixture{
				Scope:       scope,
				Region:      region,
				EventID:     eventID,
				EventName:   eventName,
				EventSource: trailEventSource(typeName),
				Username:    "mock-operator",
				EventTime:   ts.Unix(),
				Resources:   []TrailResourceFixture{{Type: typeName, Name: detail.Identifier}},
				CloudTrailEvent: mustJSON(map[string]any{
					"eventVersion": "1.09",
					"eventID":      eventID,
					"eventName":    eventName,
					"eventSource":  trailEventSource(typeName),
					"eventTime":    ts.Format(time.RFC3339),
					"awsRegion":    region,
					"userIdentity": map[string]any{"userName": "mock-operator"},
					"resources":    []map[string]any{{"resourceType": typeName, "resourceName": detail.Identifier}},
				}),
			})
			world.Oracle.TrailEventNamesByResource[detail.Identifier] = append(world.Oracle.TrailEventNamesByResource[detail.Identifier], eventName)
		}
	}
}

// fixtureLogGroup mirrors the app's row → log-group derivation: a Lambda
// function logs to /aws/lambda/<name>; a log group IS its identifier. Other
// types reuse the identifier so list-basic worlds always have a group.
func fixtureLogGroup(typeName, identifier string) string {
	if typeName == "AWS::Lambda::Function" {
		return "/aws/lambda/" + identifier
	}
	return identifier
}

func capitalizeASCII(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// trailEventSource derives a plausible eventSource from the type name
// (AWS::Logs::LogGroup -> logs.amazonaws.com).
func trailEventSource(typeName string) string {
	parts := strings.Split(typeName, "::")
	if len(parts) < 2 {
		return "mock.amazonaws.com"
	}
	return strings.ToLower(parts[1]) + ".amazonaws.com"
}

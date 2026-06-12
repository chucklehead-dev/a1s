package testworld

// CloudFormation stack events: DescribeStackEvents, the read behind the
// stack-events stream source (enter on an AWS::CloudFormation::Stack row).
// CloudFormation speaks awsQuery — POST form request, XML response — the
// same envelope ListTypes/DescribeType already use in mock.go.
//
// Every response element derives from the generated cloudformation/types
// StackEvent struct; the real cloudformation.Client round-trip in
// mock_stackevents_test.go is the Smithy fidelity gate.

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	smithytime "github.com/aws/smithy-go/time"
)

// StackEventFixture is one CloudFormation stack event served by
// DescribeStackEvents. Timestamp is epoch milliseconds; ResourceStatus
// mirrors the generated cloudformation/types.ResourceStatus enum strings.
type StackEventFixture struct {
	Region            string `json:"region"`
	StackName         string `json:"stackName"`
	EventID           string `json:"eventId"`
	LogicalResourceID string `json:"logicalResourceId"`
	ResourceType      string `json:"resourceType"`
	ResourceStatus    string `json:"resourceStatus"`
	StatusReason      string `json:"statusReason,omitempty"`
	Timestamp         int64  `json:"timestamp"`
}

// cfnStackTypeName is the CloudControl type whose rows the stack-events
// fixtures attach to.
const cfnStackTypeName = "AWS::CloudFormation::Stack"

// describeStackEvents serves cloudformation.DescribeStackEvents: one stack's
// fixtures, newest first, token-paged by "se-<offset>". An unknown stack —
// no fixture and no AWS::CloudFormation::Stack row — answers the service's
// ValidationError shape.
func (s *MockServer) describeStackEvents(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	stackName := valueString(params, "StackName")
	if errFixture, ok := s.mockError("cloudformation", "DescribeStackEvents", scopeID(region), region, stackName); ok {
		writeAWSErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	matched := make([]StackEventFixture, 0, len(world.StackEvents))
	for _, e := range world.StackEvents {
		if e.StackName != stackName {
			continue
		}
		if e.Region != "" && e.Region != region {
			continue
		}
		matched = append(matched, e)
	}
	if len(matched) == 0 && !worldHasStackRow(world, region, stackName) {
		writeAWSErrorXML(w, http.StatusBadRequest, "ValidationError",
			fmt.Sprintf("Stack with id %s does not exist", stackName))
		return http.StatusBadRequest, "unknown stack " + stackName
	}
	// Stack events return newest first; tie-break on event id for determinism.
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Timestamp != matched[j].Timestamp {
			return matched[i].Timestamp > matched[j].Timestamp
		}
		return matched[i].EventID > matched[j].EventID
	})

	offset, ok := pageOffset(valueString(params, "NextToken"), "se-", len(matched))
	if !ok {
		writeAWSErrorXML(w, http.StatusBadRequest, "ValidationError", "invalid NextToken")
		return http.StatusBadRequest, "invalid stack events NextToken"
	}
	// DescribeStackEvents has no MaxRecords parameter; the service picks the
	// page size. The mock uses the shared default.
	page, next := pageSlice(len(matched), offset, streamPageSize, "se-")

	account := firstAccount(world).ID
	var members strings.Builder
	for _, e := range matched[offset:page] {
		stackID := fmt.Sprintf("arn:aws:cloudformation:%s:%s:stack/%s/mock-stack-id", region, account, e.StackName)
		// Element names derive from cloudformation/types.StackEvent.
		members.WriteString(fmt.Sprintf(`<member><StackId>%s</StackId><EventId>%s</EventId><StackName>%s</StackName><LogicalResourceId>%s</LogicalResourceId><ResourceType>%s</ResourceType><Timestamp>%s</Timestamp><ResourceStatus>%s</ResourceStatus>%s</member>`,
			xmlEscape(stackID), xmlEscape(e.EventID), xmlEscape(e.StackName),
			xmlEscape(e.LogicalResourceID), xmlEscape(e.ResourceType),
			smithytime.FormatDateTime(time.UnixMilli(e.Timestamp).UTC()),
			xmlEscape(e.ResourceStatus), stackEventReasonXML(e.StatusReason)))
	}
	nextElement := ""
	if next != "" {
		nextElement = "<NextToken>" + xmlEscape(next) + "</NextToken>"
	}
	body := fmt.Sprintf(`<DescribeStackEventsResponse xmlns="http://cloudformation.amazonaws.com/doc/2010-05-15/"><DescribeStackEventsResult><StackEvents>%s</StackEvents>%s</DescribeStackEventsResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></DescribeStackEventsResponse>`,
		members.String(), nextElement)
	writeXML(w, body)
	return http.StatusOK, ""
}

// stackEventReasonXML renders the optional ResourceStatusReason element —
// omitted entirely when empty, so the generated client decodes nil.
func stackEventReasonXML(reason string) string {
	if reason == "" {
		return ""
	}
	return "<ResourceStatusReason>" + xmlEscape(reason) + "</ResourceStatusReason>"
}

// worldHasStackRow reports whether the world lists an
// AWS::CloudFormation::Stack row with the given identifier in the region.
func worldHasStackRow(world World, region, stackName string) bool {
	for _, page := range world.ListResources {
		if page.TypeName != cfnStackTypeName || (page.Region != "" && page.Region != region) {
			continue
		}
		for _, r := range page.Resources {
			if r.Identifier == stackName {
				return true
			}
		}
	}
	return false
}

// addStackEventFixtures seeds a deterministic DescribeStackEvents history
// for every AWS::CloudFormation::Stack row in the world (self-guarding: a
// world without the type seeds nothing). Each stack carries a short
// create-wave history — stack CREATE_IN_PROGRESS, two resources, stack
// CREATE_COMPLETE — stamped relative to generation time so window-bounded
// reads issued shortly after generation observe them. Oracle entries carry
// the chronological "logicalId/STATUS" rows per stack.
func addStackEventFixtures(world *World) {
	now := time.Now().UTC()
	if world.Oracle.StackEventRowsByStack == nil {
		world.Oracle.StackEventRowsByStack = map[string][]string{}
	}
	for _, page := range world.ListResources {
		if page.TypeName != cfnStackTypeName {
			continue
		}
		for _, r := range page.Resources {
			if len(world.Oracle.StackEventRowsByStack[r.Identifier]) > 0 {
				continue // multi-page listings repeat identifiers across worlds
			}
			steps := []struct {
				logical, resType, status, reason string
			}{
				{logical: r.Identifier, resType: cfnStackTypeName, status: "CREATE_IN_PROGRESS", reason: "User Initiated"},
				{logical: "AppBucket", resType: "AWS::S3::Bucket", status: "CREATE_IN_PROGRESS"},
				{logical: "AppBucket", resType: "AWS::S3::Bucket", status: "CREATE_COMPLETE"},
				{logical: "AppFunction", resType: "AWS::Lambda::Function", status: "CREATE_COMPLETE"},
				{logical: r.Identifier, resType: cfnStackTypeName, status: "CREATE_COMPLETE"},
			}
			for i, step := range steps {
				ts := now.Add(-time.Duration(len(steps)-i) * 3 * time.Minute)
				world.StackEvents = append(world.StackEvents, StackEventFixture{
					Region:            page.Region,
					StackName:         r.Identifier,
					EventID:           fmt.Sprintf("se-%s-%s-%02d", page.Region, r.Identifier, i+1),
					LogicalResourceID: step.logical,
					ResourceType:      step.resType,
					ResourceStatus:    step.status,
					StatusReason:      step.reason,
					Timestamp:         ts.UnixMilli(),
				})
				world.Oracle.StackEventRowsByStack[r.Identifier] = append(
					world.Oracle.StackEventRowsByStack[r.Identifier], step.logical+"/"+step.status)
			}
		}
	}
}

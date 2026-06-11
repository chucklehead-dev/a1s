package testworld

// SSM Session Manager operations: DescribeInstanceInformation and
// StartSession, both awsJson1.1 with UpperCamel member names. Every wire key
// below derives from the generated SDK types (ssm/types.InstanceInformation,
// ssm.StartSessionOutput); the real-ssm-client round-trips in
// mock_ssm_test.go are the fidelity gate.
//
// Deliberate boundary: the mock mints the StartSession payload (session id,
// stream URL, token) but does NOT model the session-manager websocket data
// channel. The plugin handoff that consumes the payload is live-tier/manual
// coverage (see docs/live-smoke-tests.md); harness tests stop at the
// StartSession call shape.

import (
	"net/http"
	"strings"
)

// describeInstanceInformation serves ssm.DescribeInstanceInformation over the
// world's SSMInstances, filtered by region and the InstanceIds string filter
// (the only filter key the app sends, hence the only one modeled).
func (s *MockServer) describeInstanceInformation(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("ssm", "DescribeInstanceInformation", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	instanceIDs, ok := ssmInstanceIDsFilter(params)
	if !ok {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidFilterKey", "only the InstanceIds filter is modeled")
		return http.StatusBadRequest, "unsupported instance information filter"
	}
	list := make([]map[string]any, 0, len(world.SSMInstances))
	for _, inst := range world.SSMInstances {
		if inst.Region != "" && inst.Region != region {
			continue
		}
		if len(instanceIDs) > 0 && !containsString(instanceIDs, inst.InstanceID) {
			continue
		}
		ping := inst.PingStatus
		if ping == "" {
			ping = "Online" // ssm/types.PingStatusOnline
		}
		// Keys from ssm/types.InstanceInformation (UpperCamel on the wire);
		// ResourceType is the ssm/types.ResourceTypeEc2Instance enum value.
		list = append(list, map[string]any{
			"InstanceId":   inst.InstanceID,
			"PingStatus":   ping,
			"PlatformName": inst.PlatformName,
			"AgentVersion": inst.AgentVersion,
			"ResourceType": "EC2Instance",
		})
	}
	writeAWSJSON(w, map[string]any{"InstanceInformationList": list})
	return http.StatusOK, ""
}

// startSSMSession serves ssm.StartSession: the target must be one of the
// world's SSM-managed instances in the signing region (mirroring the real
// service's TargetNotConnected for unmanaged targets), and a port-forwarding
// request must carry the document's port parameters. The minted payload is
// deterministic per target so call-shape assertions are stable.
func (s *MockServer) startSSMSession(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("ssm", "StartSession", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	target := valueString(params, "Target")
	if !ssmManagedInRegion(world, region, target) {
		writeAWSJSONError(w, http.StatusBadRequest, "TargetNotConnected", target+" is not connected")
		return http.StatusBadRequest, "ssm target not connected " + target
	}
	document := valueString(params, "DocumentName")
	switch document {
	case "", "SSM-SessionManagerRunShell":
		// the default interactive shell document
	case "AWS-StartPortForwardingSession":
		if !ssmHasParameter(params, "portNumber") || !ssmHasParameter(params, "localPortNumber") {
			writeAWSJSONError(w, http.StatusBadRequest, "ValidationException", "portNumber and localPortNumber are required")
			return http.StatusBadRequest, "ssm port forwarding parameters missing"
		}
	default:
		writeAWSJSONError(w, http.StatusBadRequest, "ValidationException", "session document is not modeled by this harness")
		return http.StatusBadRequest, "unmodeled ssm session document " + document
	}
	suffix := strings.ToLower(deterministicSuffix(region + "|" + target + "|" + document))
	sessionID := "mock-operator-" + suffix
	// Keys and shapes from ssm.StartSessionOutput; the StreamUrl format is
	// documented on the generated type (ssmmessages data-channel URL).
	writeAWSJSON(w, map[string]any{
		"SessionId":  sessionID,
		"TokenValue": "mock-ssm-token-" + suffix,
		"StreamUrl":  "wss://ssmmessages." + region + ".amazonaws.com/v1/data-channel/" + sessionID + "?stream=(input|output)",
	})
	return http.StatusOK, ""
}

// ssmInstanceIDsFilter extracts the InstanceIds values from the request's
// Filters list (nil when no filters were sent); ok=false for any other
// filter key, which the mock deliberately does not model.
func ssmInstanceIDsFilter(params map[string]any) ([]string, bool) {
	raw, present := params["Filters"]
	if !present {
		return nil, true
	}
	filters, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	var ids []string
	for _, f := range filters {
		filter, ok := f.(map[string]any)
		if !ok {
			return nil, false
		}
		if key, _ := filter["Key"].(string); key != "InstanceIds" {
			return nil, false
		}
		values, _ := filter["Values"].([]any)
		for _, v := range values {
			if id, ok := v.(string); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids, true
}

func ssmManagedInRegion(world World, region, target string) bool {
	for _, inst := range world.SSMInstances {
		if inst.InstanceID != target {
			continue
		}
		if inst.Region == "" || inst.Region == region {
			return true
		}
	}
	return false
}

func ssmHasParameter(params map[string]any, key string) bool {
	values, ok := params["Parameters"].(map[string]any)
	if !ok {
		return false
	}
	list, ok := values[key].([]any)
	return ok && len(list) > 0
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

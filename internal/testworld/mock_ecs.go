package testworld

// ECS operations: ListTasks, DescribeTasks, ExecuteCommand. All use
// awsAwsJson11 protocol:
//   POST /  with X-Amz-Target: AmazonEC2ContainerServiceV20141113.<Operation>
//   and a JSON body.
//
// The signing name in the Credential scope is "ecs"; serviceForRequest in
// mock.go must add "ecs" to its known signing names, and the dispatch switch
// must route the three operations.
//
// Key derivation: every response map key below is the exact JSON field name
// from the generated aws-sdk-go-v2 deserializers (the real ecs.Client
// round-trips in mock_ecs_test.go are the Smithy fidelity gate).
//
// LIVE-TIER BOUNDARY: ExecuteCommand returns an SSM session payload
// (SessionId, TokenValue, StreamUrl) identical in shape to StartSession.
// The mock mints a deterministic payload per (cluster, task, container) so
// call-shape assertions are stable. The websocket data channel the plugin
// consumes is NOT modeled — plugin handoff is live-tier/manual coverage.

import (
	"net/http"
	"strings"
)

// ecsListTasks serves ecs.ListTasks for the given cluster+service combination.
// Only filters on cluster and serviceName (the only fields the app sends).
func (s *MockServer) ecsListTasks(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("ecs", "ListTasks", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	cluster := valueString(params, "cluster")
	service := valueString(params, "serviceName")
	var arns []string
	for _, t := range world.ECSTaskFixtures {
		if t.Region != "" && t.Region != region {
			continue
		}
		if cluster != "" && t.Cluster != cluster {
			continue
		}
		if service != "" && t.ServiceName != service {
			continue
		}
		arns = append(arns, t.TaskARN)
	}
	// Keys from ecs.ListTasksOutput (UpperCamel on the wire, json11 protocol).
	writeAWSJSON(w, map[string]any{"taskArns": arns})
	return http.StatusOK, ""
}

// ecsDescribeTasks serves ecs.DescribeTasks. Returns the requested task ARNs
// from the world fixtures; unknown ARNs are listed as failures.
func (s *MockServer) ecsDescribeTasks(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("ecs", "DescribeTasks", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	// The tasks field is a JSON array in the body.
	requested := valueStringSlice(params, "tasks")
	// Build an ARN → fixture index for fast lookup.
	byARN := make(map[string]int)
	for i, t := range world.ECSTaskFixtures {
		if t.Region == "" || t.Region == region {
			byARN[t.TaskARN] = i
		}
	}
	var tasks []map[string]any
	var failures []map[string]any
	for _, arn := range requested {
		idx, ok := byARN[arn]
		if !ok {
			failures = append(failures, map[string]any{
				"arn":    arn,
				"reason": "MISSING",
			})
			continue
		}
		f := world.ECSTaskFixtures[idx]
		containers := make([]map[string]any, 0, len(f.Containers))
		for _, c := range f.Containers {
			// Keys from ecs/types.Container.
			containers = append(containers, map[string]any{
				"name":       c.Name,
				"lastStatus": c.Status,
			})
		}
		// Keys from ecs/types.Task.
		tasks = append(tasks, map[string]any{
			"taskArn":              f.TaskARN,
			"containers":           containers,
			"enableExecuteCommand": f.EnableExecuteCommand,
			"lastStatus":           "RUNNING",
		})
	}
	resp := map[string]any{"tasks": tasks}
	if len(failures) > 0 {
		resp["failures"] = failures
	}
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// ecsExecuteCommand serves ecs.ExecuteCommand. The target task must be in the
// world's ECSTaskFixtures with enableExecuteCommand=true. A deterministic
// session payload is minted per (cluster, task, container).
func (s *MockServer) ecsExecuteCommand(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("ecs", "ExecuteCommand", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	cluster := valueString(params, "cluster")
	task := valueString(params, "task")
	container := valueString(params, "container")

	var found *ECSTaskFixture
	for i := range world.ECSTaskFixtures {
		t := &world.ECSTaskFixtures[i]
		if t.Region != "" && t.Region != region {
			continue
		}
		if t.TaskARN != task {
			continue
		}
		found = t
		break
	}
	if found == nil {
		writeAWSJSONError(w, http.StatusBadRequest, "ClusterNotFoundException", "task not found: "+task)
		return http.StatusBadRequest, "ecs task not found " + task
	}
	if !found.EnableExecuteCommand {
		writeAWSJSONError(w, http.StatusBadRequest, "InvalidParameterException",
			"executeCommandEnabledForTask: This task doesn't support the execute-command feature.")
		return http.StatusBadRequest, "ecs exec disabled for task " + task
	}

	// Mint a deterministic payload per (cluster, task, container).
	suffix := strings.ToLower(deterministicSuffix(cluster + "|" + task + "|" + container + "|" + region))
	sessionID := "ecs-mock-" + suffix
	// Keys from ecs/types.Session (identical shape to ssm.StartSessionOutput).
	sess := map[string]any{
		"sessionId":  sessionID,
		"tokenValue": "mock-ecs-token-" + suffix,
		"streamUrl":  "wss://ssmmessages." + region + ".amazonaws.com/v1/data-channel/" + sessionID + "?stream=(input|output)",
	}
	// Keys from ecs.ExecuteCommandOutput.
	resp := map[string]any{
		"clusterArn":    "arn:aws:ecs:" + region + ":123456789012:cluster/" + cluster,
		"taskArn":       task,
		"containerName": container,
		"session":       sess,
		"interactive":   true,
	}
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// valueStringSlice extracts a []string from params[key]. The value may arrive
// as []any (JSON array unmarshalled from the body) or []string (form-encoded).
func valueStringSlice(params map[string]any, key string) []string {
	raw, ok := params[key]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	}
	return nil
}

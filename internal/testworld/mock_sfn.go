package testworld

// Step Functions mock operations: ListExecutions, DescribeExecution,
// StartExecution.
//
// SFN speaks awsJson1.0 with X-Amz-Target: AmazonStates.<Operation>.
// Signing name: "states".
//
// Wire key derivation:
//   - ListExecutions: derived from sfn/types.ExecutionListItem —
//     ExecutionArn, StateMachineArn, Name, Status (string), StartDate
//     (epoch seconds float), StopDate (epoch seconds float, omitted when nil).
//   - DescribeExecution: derived from sfn.DescribeExecutionOutput —
//     ExecutionArn, StateMachineArn, Name, Status, StartDate, StopDate,
//     Input, Output, Error, Cause.
//   - StartExecution: always succeeds for known state machines, returning a
//     deterministic ExecutionArn.
//
// The real SDK client round-trips in mock_sfn_test.go are the Smithy fidelity
// gate (every key derived from generated types, not invented).
//
// Execution ARN format: arn:aws:states:<region>:<account>:execution:<name>:<exec-name>
// StartExecution mints deterministic execution names as "<smName>-run-<suffix>".

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// listExecutions handles AmazonStates.ListExecutions.
func (s *MockServer) listExecutions(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	smARN := valueString(params, "stateMachineArn")
	if errFixture, ok := s.mockError("states", "ListExecutions", scopeID(region), region, smARN); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	// Find the state machine fixture by ARN.
	var found bool
	for _, sm := range world.SFNStateMachines {
		if sm.ARN == smARN && (sm.Region == "" || sm.Region == region) {
			found = true
			break
		}
	}
	if !found && smARN != "" {
		writeAWSJSONError(w, http.StatusBadRequest, "StateMachineDoesNotExist",
			fmt.Sprintf("State machine does not exist: %s", smARN))
		return http.StatusBadRequest, "unknown state machine " + smARN
	}
	wireExecs := make([]map[string]any, 0)
	for _, ex := range world.SFNExecutions {
		if ex.StateMachineARN != smARN {
			continue
		}
		if ex.Region != "" && ex.Region != region {
			continue
		}
		entry := map[string]any{
			"executionArn":    ex.ExecutionARN,
			"stateMachineArn": ex.StateMachineARN,
			"name":            ex.Name,
			"status":          ex.Status,
			"startDate":       float64(ex.StartDate) / 1e3,
		}
		if ex.StopDate > 0 {
			entry["stopDate"] = float64(ex.StopDate) / 1e3
		}
		wireExecs = append(wireExecs, entry)
	}
	writeAWSJSON(w, map[string]any{"executions": wireExecs})
	return http.StatusOK, ""
}

// describeExecution handles AmazonStates.DescribeExecution.
func (s *MockServer) describeExecution(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	execARN := valueString(params, "executionArn")
	if errFixture, ok := s.mockError("states", "DescribeExecution", scopeID(region), region, execARN); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	for _, ex := range world.SFNExecutions {
		if ex.ExecutionARN != execARN {
			continue
		}
		if ex.Region != "" && ex.Region != region {
			continue
		}
		resp := map[string]any{
			"executionArn":    ex.ExecutionARN,
			"stateMachineArn": ex.StateMachineARN,
			"name":            ex.Name,
			"status":          ex.Status,
			"startDate":       float64(ex.StartDate) / 1e3,
			"input":           ex.Input,
		}
		if ex.StopDate > 0 {
			resp["stopDate"] = float64(ex.StopDate) / 1e3
		}
		if ex.Output != "" {
			resp["output"] = ex.Output
		}
		if ex.Error != "" {
			resp["error"] = ex.Error
		}
		if ex.Cause != "" {
			resp["cause"] = ex.Cause
		}
		writeAWSJSON(w, resp)
		return http.StatusOK, ""
	}
	writeAWSJSONError(w, http.StatusBadRequest, "ExecutionDoesNotExist",
		fmt.Sprintf("Execution does not exist: %s", execARN))
	return http.StatusBadRequest, "unknown execution " + execARN
}

// startExecution handles AmazonStates.StartExecution.
func (s *MockServer) startExecution(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	smARN := valueString(params, "stateMachineArn")
	name := valueString(params, "name")
	if errFixture, ok := s.mockError("states", "StartExecution", scopeID(region), region, smARN); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	// Validate the state machine exists.
	var smName string
	for _, sm := range world.SFNStateMachines {
		if sm.ARN == smARN && (sm.Region == "" || sm.Region == region) {
			smName = sm.Name
			break
		}
	}
	if smName == "" && smARN != "" {
		writeAWSJSONError(w, http.StatusBadRequest, "StateMachineDoesNotExist",
			fmt.Sprintf("State machine does not exist: %s", smARN))
		return http.StatusBadRequest, "unknown state machine " + smARN
	}
	if name == "" {
		// Mint a deterministic execution name.
		name = smName + "-run-" + deterministicSuffix(smARN+smName)
	}
	// Derive the account from the state machine ARN.
	// ARN format: arn:aws:states:<region>:<account>:stateMachine:<name>
	parts := strings.SplitN(smARN, ":", 7)
	account := "000000000000"
	if len(parts) >= 5 {
		account = parts[4]
	}
	execARN := fmt.Sprintf("arn:aws:states:%s:%s:execution:%s:%s", region, account, smName, name)
	startDate := float64(time.Now().UnixMilli()) / 1e3
	writeAWSJSON(w, map[string]any{
		"executionArn": execARN,
		"startDate":    startDate,
	})
	return http.StatusOK, ""
}

// SFNStateMachineFixture is one Step Functions state machine in the world.
type SFNStateMachineFixture struct {
	Region     string `json:"region,omitempty"`
	ARN        string `json:"arn"`
	Name       string `json:"name"`
	Definition string `json:"definition,omitempty"` // ASL JSON
}

// SFNExecutionFixture is one execution for a state machine.
// StartDate/StopDate are epoch milliseconds (matching other fixtures).
// Status mirrors sfn/types.ExecutionStatus string values.
type SFNExecutionFixture struct {
	Region          string `json:"region,omitempty"`
	StateMachineARN string `json:"stateMachineArn"`
	ExecutionARN    string `json:"executionArn"`
	Name            string `json:"name"`
	Status          string `json:"status"`             // RUNNING, SUCCEEDED, FAILED, TIMED_OUT, ABORTED
	StartDate       int64  `json:"startDate"`          // epoch millis
	StopDate        int64  `json:"stopDate,omitempty"` // epoch millis; 0 = still running
	Input           string `json:"input,omitempty"`
	Output          string `json:"output,omitempty"`
	Error           string `json:"error,omitempty"`
	Cause           string `json:"cause,omitempty"`
}

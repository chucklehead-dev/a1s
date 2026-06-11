package sfn

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// ExecutionsMsg delivers the result of a ListExecutions call. Gen guards
// against stale deliveries.
type ExecutionsMsg struct {
	Gen        int
	Executions []awsclient.SFNExecution
	Err        error
}

// ExecutionDetailMsg delivers the result of a DescribeExecution call. Gen
// guards against stale deliveries.
type ExecutionDetailMsg struct {
	Gen    int
	Detail awsclient.SFNExecutionDetail
	Err    error
}

// StartExecutionResultMsg carries the outcome of one StartExecution call.
type StartExecutionResultMsg struct {
	Gen          int
	ExecutionARN string
	Err          error
}

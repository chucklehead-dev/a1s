package sfn

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds each AWS call issued by the sfn cluster.
const CallTimeout = 30 * time.Second

// ListExecutions issues a ListExecutions call and returns the result as an
// ExecutionsMsg.
func ListExecutions(client awsclient.SFNExecutionLister, stateMachineARN string, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		executions, err := client.ListExecutions(ctx, stateMachineARN)
		return ExecutionsMsg{Gen: gen, Executions: executions, Err: err}
	}
}

// DescribeExecution issues a DescribeExecution call and returns the result as
// an ExecutionDetailMsg.
func DescribeExecution(client awsclient.SFNExecutionDescriber, executionARN string, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		detail, err := client.DescribeExecution(ctx, executionARN)
		return ExecutionDetailMsg{Gen: gen, Detail: detail, Err: err}
	}
}

// StartExecution issues a StartExecution call and returns the result as a
// StartExecutionResultMsg.
func StartExecution(client awsclient.SFNExecutionStarter, stateMachineARN, name, inputJSON string, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		arn, err := client.StartExecution(ctx, stateMachineARN, name, inputJSON)
		return StartExecutionResultMsg{Gen: gen, ExecutionARN: arn, Err: err}
	}
}

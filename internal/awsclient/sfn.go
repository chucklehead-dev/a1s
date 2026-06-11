package awsclient

// Step Functions seam: narrow interfaces for the operations the svc/sfn cluster
// needs — ListExecutions, DescribeExecution, and StartExecution — plus the
// SDK-backed adapters. All aws-sdk-go-v2 usage stays here per the layering
// rules in docs/ARCHITECTURE.md.

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
)

// SFNExecutionStatus is the execution status enum, mirroring sfn/types.
type SFNExecutionStatus string

const (
	SFNExecutionStatusRunning   SFNExecutionStatus = "RUNNING"
	SFNExecutionStatusSucceeded SFNExecutionStatus = "SUCCEEDED"
	SFNExecutionStatusFailed    SFNExecutionStatus = "FAILED"
	SFNExecutionStatusTimedOut  SFNExecutionStatus = "TIMED_OUT"
	SFNExecutionStatusAborted   SFNExecutionStatus = "ABORTED"
)

// SFNExecution is one execution summary from ListExecutions.
type SFNExecution struct {
	ExecutionARN    string
	Name            string
	Status          SFNExecutionStatus
	StartDate       time.Time
	StopDate        time.Time // zero if still running
	StateMachineARN string
}

// SFNExecutionDetail is the full execution detail from DescribeExecution.
type SFNExecutionDetail struct {
	ExecutionARN    string
	Name            string
	Status          SFNExecutionStatus
	StartDate       time.Time
	StopDate        time.Time
	Input           string // raw JSON input
	Output          string // raw JSON output; "" if not yet available
	Error           string // error cause for FAILED executions
	Cause           string
	StateMachineARN string
}

// SFNExecutionLister lists executions for a state machine.
type SFNExecutionLister interface {
	ListExecutions(ctx context.Context, stateMachineARN string) ([]SFNExecution, error)
}

// SFNExecutionDescriber describes a single execution's full detail.
type SFNExecutionDescriber interface {
	DescribeExecution(ctx context.Context, executionARN string) (SFNExecutionDetail, error)
}

// SFNExecutionStarter starts a new execution on a state machine.
type SFNExecutionStarter interface {
	StartExecution(ctx context.Context, stateMachineARN, name, inputJSON string) (string, error)
}

// SFNClient combines all three capabilities; the SDK-backed adapter implements
// it as one struct so the lazy accessor in aws_sfn.go can cache a single client.
type SFNClient interface {
	SFNExecutionLister
	SFNExecutionDescriber
	SFNExecutionStarter
}

// SFNAdapter is the production SFNClient over an SDK sfn.Client.
type SFNAdapter struct{ S *sfn.Client }

func (a SFNAdapter) ListExecutions(ctx context.Context, stateMachineARN string) ([]SFNExecution, error) {
	out, err := a.S.ListExecutions(ctx, &sfn.ListExecutionsInput{
		StateMachineArn: aws.String(stateMachineARN),
	})
	if err != nil {
		return nil, fmt.Errorf("list executions for %s: %w", stateMachineARN, err)
	}
	execs := make([]SFNExecution, 0, len(out.Executions))
	for _, e := range out.Executions {
		ex := SFNExecution{
			ExecutionARN:    aws.ToString(e.ExecutionArn),
			Name:            aws.ToString(e.Name),
			Status:          SFNExecutionStatus(string(e.Status)),
			StartDate:       aws.ToTime(e.StartDate).UTC(),
			StateMachineARN: aws.ToString(e.StateMachineArn),
		}
		if e.StopDate != nil {
			ex.StopDate = aws.ToTime(e.StopDate).UTC()
		}
		execs = append(execs, ex)
	}
	return execs, nil
}

func (a SFNAdapter) DescribeExecution(ctx context.Context, executionARN string) (SFNExecutionDetail, error) {
	out, err := a.S.DescribeExecution(ctx, &sfn.DescribeExecutionInput{
		ExecutionArn: aws.String(executionARN),
	})
	if err != nil {
		return SFNExecutionDetail{}, fmt.Errorf("describe execution %s: %w", executionARN, err)
	}
	d := SFNExecutionDetail{
		ExecutionARN:    aws.ToString(out.ExecutionArn),
		Name:            aws.ToString(out.Name),
		Status:          SFNExecutionStatus(string(out.Status)),
		StartDate:       aws.ToTime(out.StartDate).UTC(),
		Input:           aws.ToString(out.Input),
		Output:          aws.ToString(out.Output),
		Error:           aws.ToString(out.Error),
		Cause:           aws.ToString(out.Cause),
		StateMachineARN: aws.ToString(out.StateMachineArn),
	}
	if out.StopDate != nil {
		d.StopDate = aws.ToTime(out.StopDate).UTC()
	}
	return d, nil
}

func (a SFNAdapter) StartExecution(ctx context.Context, stateMachineARN, name, inputJSON string) (string, error) {
	input := &sfn.StartExecutionInput{
		StateMachineArn: aws.String(stateMachineARN),
	}
	if name != "" {
		input.Name = aws.String(name)
	}
	if inputJSON != "" {
		input.Input = aws.String(inputJSON)
	}
	out, err := a.S.StartExecution(ctx, input)
	if err != nil {
		return "", fmt.Errorf("start execution for %s: %w", stateMachineARN, err)
	}
	return aws.ToString(out.ExecutionArn), nil
}


package testworld

// Smithy-fidelity round-trips for the SFN operations: the REAL generated sfn
// client drives the mock so the generated awsJson1.0 deserializers prove the
// wire shapes (camelCase keys, epoch-seconds float timestamps, ARN fields)
// match the smithy models.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
)

const (
	testSMARN   = "arn:aws:states:us-east-1:111111111111:stateMachine:test-machine"
	testSMName  = "test-machine"
	testExecARN = "arn:aws:states:us-east-1:111111111111:execution:test-machine:run-1"
)

func sfnTestWorld() World {
	now := time.Now()
	startMS := now.Add(-5 * time.Minute).UnixMilli()
	stopMS := now.Add(-1 * time.Minute).UnixMilli()
	return World{
		Regions:  []string{"us-east-1"},
		Accounts: []Account{{ID: "111111111111", Name: "Test"}},
		SFNStateMachines: []SFNStateMachineFixture{
			{
				Region: "us-east-1",
				ARN:    testSMARN,
				Name:   testSMName,
			},
		},
		SFNExecutions: []SFNExecutionFixture{
			{
				Region:          "us-east-1",
				StateMachineARN: testSMARN,
				ExecutionARN:    testExecARN,
				Name:            "run-1",
				Status:          "SUCCEEDED",
				StartDate:       startMS,
				StopDate:        stopMS,
				Input:           `{"key":"value"}`,
				Output:          `{"result":"ok"}`,
			},
			{
				Region:          "us-east-1",
				StateMachineARN: testSMARN,
				ExecutionARN:    "arn:aws:states:us-east-1:111111111111:execution:test-machine:run-2",
				Name:            "run-2",
				Status:          "RUNNING",
				StartDate:       time.Now().Add(-30 * time.Second).UnixMilli(),
				Input:           `{}`,
			},
		},
		AWSMock: AWSMock{AllowedServices: []string{"states"}},
	}
}

func TestMockServerModelsSFNListExecutions(t *testing.T) {
	world := sfnTestWorld()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := sfn.New(sfn.Options{
		Region:       "us-east-1",
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
	ctx := context.Background()

	out, err := client.ListExecutions(ctx, &sfn.ListExecutionsInput{
		StateMachineArn: aws.String(testSMARN),
	})
	if err != nil {
		t.Fatalf("ListExecutions: %v", err)
	}
	if len(out.Executions) != 2 {
		t.Fatalf("got %d executions, want 2", len(out.Executions))
	}

	// Verify generated-type field access.
	found := false
	for _, e := range out.Executions {
		if aws.ToString(e.Name) == "run-1" {
			found = true
			if aws.ToString(e.ExecutionArn) != testExecARN {
				t.Errorf("ExecutionArn = %q, want %q", aws.ToString(e.ExecutionArn), testExecARN)
			}
			if string(e.Status) != "SUCCEEDED" {
				t.Errorf("Status = %q, want SUCCEEDED", string(e.Status))
			}
			// StartDate must be a non-zero time.
			if e.StartDate == nil || e.StartDate.IsZero() {
				t.Error("StartDate is zero for run-1")
			}
			// StopDate must be set for SUCCEEDED.
			if e.StopDate == nil || e.StopDate.IsZero() {
				t.Error("StopDate is zero for SUCCEEDED run-1")
			}
		}
	}
	if !found {
		t.Error("run-1 not found in execution list")
	}

	// Unknown state machine → StateMachineDoesNotExist.
	_, err = client.ListExecutions(ctx, &sfn.ListExecutionsInput{
		StateMachineArn: aws.String("arn:aws:states:us-east-1:111111111111:stateMachine:nonexistent"),
	})
	if err == nil {
		t.Fatal("expected error for unknown state machine, got nil")
	}
}

func TestMockServerModelsSFNDescribeExecution(t *testing.T) {
	world := sfnTestWorld()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := sfn.New(sfn.Options{
		Region:       "us-east-1",
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
	ctx := context.Background()

	out, err := client.DescribeExecution(ctx, &sfn.DescribeExecutionInput{
		ExecutionArn: aws.String(testExecARN),
	})
	if err != nil {
		t.Fatalf("DescribeExecution: %v", err)
	}
	if aws.ToString(out.Name) != "run-1" {
		t.Errorf("Name = %q, want run-1", aws.ToString(out.Name))
	}
	if string(out.Status) != "SUCCEEDED" {
		t.Errorf("Status = %q, want SUCCEEDED", string(out.Status))
	}
	if aws.ToString(out.Input) != `{"key":"value"}` {
		t.Errorf("Input = %q, want {\"key\":\"value\"}", aws.ToString(out.Input))
	}
	if aws.ToString(out.Output) != `{"result":"ok"}` {
		t.Errorf("Output = %q, want {\"result\":\"ok\"}", aws.ToString(out.Output))
	}
	if out.StartDate == nil || out.StartDate.IsZero() {
		t.Error("StartDate is zero")
	}
	// StopDate must be present for SUCCEEDED.
	if out.StopDate == nil || out.StopDate.IsZero() {
		t.Error("StopDate is zero for SUCCEEDED execution")
	}

	// Unknown execution → ExecutionDoesNotExist.
	_, err = client.DescribeExecution(ctx, &sfn.DescribeExecutionInput{
		ExecutionArn: aws.String("arn:aws:states:us-east-1:111111111111:execution:test-machine:nonexistent"),
	})
	if err == nil {
		t.Fatal("expected error for unknown execution, got nil")
	}
}

func TestMockServerModelsSFNStartExecution(t *testing.T) {
	world := sfnTestWorld()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := sfn.New(sfn.Options{
		Region:       "us-east-1",
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
	ctx := context.Background()

	out, err := client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: aws.String(testSMARN),
		Name:            aws.String("my-new-run"),
		Input:           aws.String(`{"hello":"world"}`),
	})
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}
	if out.ExecutionArn == nil || *out.ExecutionArn == "" {
		t.Error("ExecutionArn is empty")
	}
	if !strings.HasSuffix(*out.ExecutionArn, ":my-new-run") {
		t.Errorf("ExecutionArn = %q, expected suffix :my-new-run", *out.ExecutionArn)
	}
	if out.StartDate == nil || out.StartDate.IsZero() {
		t.Error("StartDate is zero")
	}

	// Auto-generated name when Name is not provided.
	out2, err := client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: aws.String(testSMARN),
		Input:           aws.String(`{}`),
	})
	if err != nil {
		t.Fatalf("StartExecution (auto-name): %v", err)
	}
	if out2.ExecutionArn == nil || *out2.ExecutionArn == "" {
		t.Error("auto-named ExecutionArn is empty")
	}

	// Unknown state machine.
	_, err = client.StartExecution(ctx, &sfn.StartExecutionInput{
		StateMachineArn: aws.String("arn:aws:states:us-east-1:111111111111:stateMachine:no-such"),
	})
	if err == nil {
		t.Fatal("expected error for unknown state machine, got nil")
	}
}

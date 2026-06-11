package sfn_test

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/svc/sfn"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeHost satisfies sfn.Host for tests.
type fakeHost struct {
	status string
	busy   bool
	errLog []string
}

func (h *fakeHost) SetStatus(s string)       { h.status = s }
func (h *fakeHost) SetBusy(b bool) tea.Cmd   { h.busy = b; return nil }
func (h *fakeHost) ShowSFNError(t, d string) { h.errLog = append(h.errLog, t+": "+d) }

// listExecsClient is a minimal SFNExecutionLister for loader tests.
type listExecsClient struct{ execs []awsclient.SFNExecution }

func (c *listExecsClient) ListExecutions(_ context.Context, _ string) ([]awsclient.SFNExecution, error) {
	return c.execs, nil
}

type listExecsErrClient struct{ err error }

func (c *listExecsErrClient) ListExecutions(_ context.Context, _ string) ([]awsclient.SFNExecution, error) {
	return nil, c.err
}

type startExecClient struct{ arn string }

func (c *startExecClient) StartExecution(_ context.Context, _, _, _ string) (string, error) {
	return c.arn, nil
}

type describeExecClient struct{ detail awsclient.SFNExecutionDetail }

func (c *describeExecClient) DescribeExecution(_ context.Context, _ string) (awsclient.SFNExecutionDetail, error) {
	return c.detail, nil
}

func TestComponent_New(t *testing.T) {
	km := appkeys.Default()
	styles := theme.FromPalette(theme.Default)
	c := sfn.New(sfn.Options{Keys: km, Styles: styles})
	if len(c.Session.Keys.Up.Keys()) == 0 {
		t.Error("keys not populated")
	}
}

func TestComponent_ApplyStyles(t *testing.T) {
	km := appkeys.Default()
	c := sfn.New(sfn.Options{Keys: km})
	c.ApplyStyles(theme.FromPalette(theme.Default))
	// No panic = pass; style applied without error.
}

func TestLoaders_ListExecutions(t *testing.T) {
	gen := 42
	now := time.Now()
	execs := []awsclient.SFNExecution{
		{
			ExecutionARN:    "arn:aws:states:us-east-1:111111111111:execution:my-machine:run-1",
			Name:            "run-1",
			Status:          awsclient.SFNExecutionStatusRunning,
			StartDate:       now,
			StateMachineARN: "arn:aws:states:us-east-1:111111111111:stateMachine:my-machine",
		},
	}
	cmd := sfn.ListExecutions(&listExecsClient{execs: execs}, "arn:...", gen)
	msg := cmd()
	execsMsg, ok := msg.(sfn.ExecutionsMsg)
	if !ok {
		t.Fatalf("got %T, want sfn.ExecutionsMsg", msg)
	}
	if execsMsg.Gen != gen {
		t.Errorf("Gen = %d, want %d", execsMsg.Gen, gen)
	}
	if len(execsMsg.Executions) != 1 {
		t.Fatalf("got %d executions, want 1", len(execsMsg.Executions))
	}
	if execsMsg.Executions[0].Name != "run-1" {
		t.Errorf("Name = %q, want run-1", execsMsg.Executions[0].Name)
	}
}

func TestLoaders_ListExecutions_Error(t *testing.T) {
	sentinel := errors.New("access denied")
	cmd := sfn.ListExecutions(&listExecsErrClient{err: sentinel}, "arn:...", 1)
	msg := cmd()
	execsMsg, ok := msg.(sfn.ExecutionsMsg)
	if !ok {
		t.Fatalf("got %T, want sfn.ExecutionsMsg", msg)
	}
	if !errors.Is(execsMsg.Err, sentinel) {
		t.Errorf("Err = %v, want %v", execsMsg.Err, sentinel)
	}
}

func TestLoaders_StartExecution(t *testing.T) {
	wantARN := "arn:aws:states:us-east-1:111111111111:execution:my-machine:run-2"
	cmd := sfn.StartExecution(&startExecClient{arn: wantARN}, "arn:sm", "run-2", `{}`, 5)
	msg := cmd()
	resultMsg, ok := msg.(sfn.StartExecutionResultMsg)
	if !ok {
		t.Fatalf("got %T, want sfn.StartExecutionResultMsg", msg)
	}
	if resultMsg.ExecutionARN != wantARN {
		t.Errorf("ExecutionARN = %q, want %q", resultMsg.ExecutionARN, wantARN)
	}
	if resultMsg.Err != nil {
		t.Errorf("unexpected error: %v", resultMsg.Err)
	}
}

func TestLoaders_DescribeExecution(t *testing.T) {
	want := awsclient.SFNExecutionDetail{
		ExecutionARN: "arn:exec-1",
		Name:         "run-1",
		Status:       awsclient.SFNExecutionStatusSucceeded,
		Input:        `{"key":"value"}`,
		Output:       `{"result":"ok"}`,
	}
	cmd := sfn.DescribeExecution(&describeExecClient{detail: want}, want.ExecutionARN, 7)
	msg := cmd()
	detailMsg, ok := msg.(sfn.ExecutionDetailMsg)
	if !ok {
		t.Fatalf("got %T, want sfn.ExecutionDetailMsg", msg)
	}
	if detailMsg.Gen != 7 {
		t.Errorf("Gen = %d, want 7", detailMsg.Gen)
	}
	if detailMsg.Detail.Name != "run-1" {
		t.Errorf("Name = %q, want run-1", detailMsg.Detail.Name)
	}
	if detailMsg.Detail.Input != want.Input {
		t.Errorf("Input = %q, want %q", detailMsg.Detail.Input, want.Input)
	}
}

package awsclient

// ECS ExecuteCommand seams: task listing, task description, and the
// ExecuteCommand call that returns the SSM session payload for plugin handoff.
// The session channel (the websocket data channel) is NOT modeled here — the
// app hands the ExecuteCommand payload to session-manager-plugin via
// tea.ExecProcess (see internal/app/svc/ecs), exactly like the AWS CLI.

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecssdk "github.com/aws/aws-sdk-go-v2/service/ecs"
)

// ECSTaskInfo describes one running task resolved during the exec flow.
type ECSTaskInfo struct {
	// TaskARN is the full task ARN (e.g. arn:aws:ecs:…:task/cluster/id).
	TaskARN string
	// ShortID is the trailing 12-character task ID, used for display.
	ShortID string
	// Containers are the containers running inside the task.
	Containers []ECSContainerInfo
	// EnableExecuteCommand reports whether the task was started with
	// ecs:ExecuteCommand enabled.
	EnableExecuteCommand bool
}

// ECSContainerInfo describes one container within a task.
type ECSContainerInfo struct {
	Name   string
	Status string // last known status (RUNNING, STOPPED, etc.)
}

// ECSTaskLister lists running tasks for a service within a cluster.
type ECSTaskLister interface {
	ListTasks(ctx context.Context, cluster, service string) ([]string, error)
}

// ECSTaskDescriber describes tasks by their ARNs (resolving containers and
// enableExecuteCommand state).
type ECSTaskDescriber interface {
	DescribeTasks(ctx context.Context, cluster string, taskARNs []string) ([]ECSTaskInfo, error)
}

// ECSExecuteCommander issues ExecuteCommand and returns the SSM session
// payload that session-manager-plugin consumes.
type ECSExecuteCommander interface {
	ExecuteCommand(ctx context.Context, req ECSExecRequest) (SSMSession, error)
}

// ECSExecAPI bundles all three seams the ECS exec flow needs.
type ECSExecAPI interface {
	ECSTaskLister
	ECSTaskDescriber
	ECSExecuteCommander
}

// ECSExecRequest selects the container to exec into.
type ECSExecRequest struct {
	Cluster   string
	TaskARN   string
	Container string // empty = let ECS pick the default (first) container
	Command   string // the shell command to run; "/bin/sh" for interactive
}

// ECSClient is the production ECSExecAPI over an ECS client.
type ECSClient struct{ ECS *ecssdk.Client }

func (c ECSClient) ListTasks(ctx context.Context, cluster, service string) ([]string, error) {
	var arns []string
	var nextToken *string
	for {
		out, err := c.ECS.ListTasks(ctx, &ecssdk.ListTasksInput{
			Cluster:     aws.String(cluster),
			ServiceName: aws.String(service),
			NextToken:   nextToken,
		})
		if err != nil {
			return nil, fmt.Errorf("list tasks for %s/%s: %w", cluster, service, err)
		}
		arns = append(arns, out.TaskArns...)
		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}
	return arns, nil
}

func (c ECSClient) DescribeTasks(ctx context.Context, cluster string, taskARNs []string) ([]ECSTaskInfo, error) {
	if len(taskARNs) == 0 {
		return nil, nil
	}
	out, err := c.ECS.DescribeTasks(ctx, &ecssdk.DescribeTasksInput{
		Cluster: aws.String(cluster),
		Tasks:   taskARNs,
	})
	if err != nil {
		return nil, fmt.Errorf("describe tasks in %s: %w", cluster, err)
	}
	infos := make([]ECSTaskInfo, 0, len(out.Tasks))
	for _, task := range out.Tasks {
		arn := aws.ToString(task.TaskArn)
		info := ECSTaskInfo{
			TaskARN:              arn,
			ShortID:              ecsShortID(arn),
			EnableExecuteCommand: task.EnableExecuteCommand,
		}
		for _, c := range task.Containers {
			info.Containers = append(info.Containers, ECSContainerInfo{
				Name:   aws.ToString(c.Name),
				Status: aws.ToString(c.LastStatus),
			})
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func (c ECSClient) ExecuteCommand(ctx context.Context, req ECSExecRequest) (SSMSession, error) {
	in := &ecssdk.ExecuteCommandInput{
		Cluster:     aws.String(req.Cluster),
		Task:        aws.String(req.TaskARN),
		Command:     aws.String(req.Command),
		Interactive: true,
	}
	if req.Container != "" {
		in.Container = aws.String(req.Container)
	}
	out, err := c.ECS.ExecuteCommand(ctx, in)
	if err != nil {
		return SSMSession{}, fmt.Errorf("ECS execute command on %s: %w", req.TaskARN, err)
	}
	if out.Session == nil {
		return SSMSession{}, fmt.Errorf("ECS execute command returned nil session for %s", req.TaskARN)
	}
	sess := out.Session
	return SSMSession{
		SessionID:  aws.ToString(sess.SessionId),
		StreamURL:  aws.ToString(sess.StreamUrl),
		TokenValue: aws.ToString(sess.TokenValue),
	}, nil
}

// ecsShortID extracts the trailing task-ID component from a full task ARN.
// ECS task ARNs have the form:
//
//	arn:aws:ecs:<region>:<account>:task/<cluster>/<taskid>  (new format)
//	arn:aws:ecs:<region>:<account>:task/<taskid>            (old format)
//
// The short ID is the last path component.
func ecsShortID(arn string) string {
	last := arn
	for i := len(arn) - 1; i >= 0; i-- {
		if arn[i] == '/' {
			last = arn[i+1:]
			break
		}
	}
	if len(last) > 12 {
		return last[len(last)-12:]
	}
	return last
}

// ECSEndpoint is the ECS endpoint URL handed to session-manager-plugin as the
// final argv element (mirroring SSMEndpoint). It honors the same
// AWS_ENDPOINT_URL[_ECS] override so harness mocks observe the handoff too.
func ECSEndpoint(region string) string {
	var override *string
	ApplyBaseEndpoint(&override, "ECS")
	if override != nil {
		return *override
	}
	return "https://ecs." + region + ".amazonaws.com"
}

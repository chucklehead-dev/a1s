package testworld

// Smithy-fidelity round-trips for ECS operations: the REAL generated ecs.Client
// drives the mock, so the generated awsAwsJson11 (de)serializers prove the wire
// shapes (X-Amz-Target header, JSON body, JSON response) match the Smithy model.
//
// Operations covered: ListTasks, DescribeTasks, ExecuteCommand.
//
// NOT modeled (live-tier-only per the design):
//   - The session-manager websocket data channel (plugin handoff).
//   - Task auto-scaling, service deployments, cluster lifecycle.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	ecssdk "github.com/aws/aws-sdk-go-v2/service/ecs"
)

const (
	testECSCluster    = "prod-cluster"
	testECSService    = "api-service"
	testECSTaskARN    = "arn:aws:ecs:us-east-1:123456789012:task/prod-cluster/abcdef123456"
	testECSTaskARN2   = "arn:aws:ecs:us-east-1:123456789012:task/prod-cluster/fedcba987654"
	testECSRegion     = "us-east-1"
	testECSContainerA = "app"
	testECSContainerB = "sidecar"
)

// ecsWorld builds a list-basic world extended with ECS task fixtures.
func ecsWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 77, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	world.ECSTaskFixtures = []ECSTaskFixture{
		{
			Region:               testECSRegion,
			Cluster:              testECSCluster,
			ServiceName:          testECSService,
			TaskARN:              testECSTaskARN,
			EnableExecuteCommand: true,
			Containers: []ECSContainerFixture{
				{Name: testECSContainerA, Status: "RUNNING"},
				{Name: testECSContainerB, Status: "RUNNING"},
			},
		},
		{
			Region:               testECSRegion,
			Cluster:              testECSCluster,
			ServiceName:          testECSService,
			TaskARN:              testECSTaskARN2,
			EnableExecuteCommand: false, // exec disabled
			Containers: []ECSContainerFixture{
				{Name: testECSContainerA, Status: "RUNNING"},
			},
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "ecs")
	return world
}

func ecsTestClient(t *testing.T, world World) *ecssdk.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return ecssdk.New(ecssdk.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
}

// ─── ListTasks ───────────────────────────────────────────────────────────────

func TestECSMockListTasks_ReturnsClusterServiceTasks(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	out, err := client.ListTasks(ctx, &ecssdk.ListTasksInput{
		Cluster:     aws.String(testECSCluster),
		ServiceName: aws.String(testECSService),
	})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(out.TaskArns) != 2 {
		t.Errorf("ListTasks ARN count = %d, want 2", len(out.TaskArns))
	}
	found := false
	for _, arn := range out.TaskArns {
		if arn == testECSTaskARN {
			found = true
		}
	}
	if !found {
		t.Errorf("ListTasks did not return %s", testECSTaskARN)
	}
}

func TestECSMockListTasks_FiltersByCluster(t *testing.T) {
	world := ecsWorld(t)
	// Add a task in a different cluster.
	world.ECSTaskFixtures = append(world.ECSTaskFixtures, ECSTaskFixture{
		Region:               testECSRegion,
		Cluster:              "other-cluster",
		ServiceName:          "other-service",
		TaskARN:              "arn:aws:ecs:us-east-1:123:task/other-cluster/aaa",
		EnableExecuteCommand: true,
		Containers:           []ECSContainerFixture{{Name: "x", Status: "RUNNING"}},
	})
	client := ecsTestClient(t, world)
	ctx := context.Background()

	out, err := client.ListTasks(ctx, &ecssdk.ListTasksInput{
		Cluster: aws.String(testECSCluster),
	})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	for _, arn := range out.TaskArns {
		if arn == "arn:aws:ecs:us-east-1:123:task/other-cluster/aaa" {
			t.Error("ListTasks returned a task from a different cluster")
		}
	}
}

// ─── DescribeTasks ────────────────────────────────────────────────────────────

func TestECSMockDescribeTasks_ReturnsContainersAndExecFlag(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	out, err := client.DescribeTasks(ctx, &ecssdk.DescribeTasksInput{
		Cluster: aws.String(testECSCluster),
		Tasks:   []string{testECSTaskARN},
	})
	if err != nil {
		t.Fatalf("DescribeTasks: %v", err)
	}
	if len(out.Tasks) != 1 {
		t.Fatalf("DescribeTasks task count = %d, want 1", len(out.Tasks))
	}
	task := out.Tasks[0]
	if aws.ToString(task.TaskArn) != testECSTaskARN {
		t.Errorf("TaskArn = %q, want %s", aws.ToString(task.TaskArn), testECSTaskARN)
	}
	if !task.EnableExecuteCommand {
		t.Error("EnableExecuteCommand = false, want true for the exec-enabled task")
	}
	if len(task.Containers) != 2 {
		t.Fatalf("Containers count = %d, want 2", len(task.Containers))
	}
	containerNames := map[string]bool{}
	for _, c := range task.Containers {
		containerNames[aws.ToString(c.Name)] = true
	}
	if !containerNames[testECSContainerA] || !containerNames[testECSContainerB] {
		t.Errorf("Containers = %v, want %s and %s", containerNames, testECSContainerA, testECSContainerB)
	}
}

func TestECSMockDescribeTasks_ExecDisabledTask(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	out, err := client.DescribeTasks(ctx, &ecssdk.DescribeTasksInput{
		Cluster: aws.String(testECSCluster),
		Tasks:   []string{testECSTaskARN2},
	})
	if err != nil {
		t.Fatalf("DescribeTasks: %v", err)
	}
	if len(out.Tasks) != 1 {
		t.Fatalf("DescribeTasks task count = %d, want 1", len(out.Tasks))
	}
	if out.Tasks[0].EnableExecuteCommand {
		t.Error("EnableExecuteCommand = true for the exec-disabled task")
	}
}

func TestECSMockDescribeTasks_UnknownARNAppearInFailures(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	out, err := client.DescribeTasks(ctx, &ecssdk.DescribeTasksInput{
		Cluster: aws.String(testECSCluster),
		Tasks:   []string{"arn:aws:ecs:us-east-1:123:task/cluster/unknown"},
	})
	if err != nil {
		t.Fatalf("DescribeTasks: %v", err)
	}
	if len(out.Tasks) != 0 {
		t.Errorf("DescribeTasks tasks count = %d, want 0 for unknown ARN", len(out.Tasks))
	}
	if len(out.Failures) != 1 {
		t.Errorf("DescribeTasks failures count = %d, want 1 for unknown ARN", len(out.Failures))
	}
}

// ─── ExecuteCommand ────────────────────────────────────────────────────────

func TestECSMockExecuteCommand_ReturnsSessionPayload(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	out, err := client.ExecuteCommand(ctx, &ecssdk.ExecuteCommandInput{
		Cluster:     aws.String(testECSCluster),
		Task:        aws.String(testECSTaskARN),
		Container:   aws.String(testECSContainerA),
		Command:     aws.String("/bin/sh"),
		Interactive: true,
	})
	if err != nil {
		t.Fatalf("ExecuteCommand: %v", err)
	}
	if out.Session == nil {
		t.Fatal("ExecuteCommand returned nil session")
	}
	if aws.ToString(out.Session.SessionId) == "" {
		t.Error("Session.SessionId is empty")
	}
	if aws.ToString(out.Session.TokenValue) == "" {
		t.Error("Session.TokenValue is empty")
	}
	if aws.ToString(out.Session.StreamUrl) == "" {
		t.Error("Session.StreamUrl is empty")
	}
	// Deterministic: calling again with the same inputs returns the same session id.
	out2, err := client.ExecuteCommand(ctx, &ecssdk.ExecuteCommandInput{
		Cluster:     aws.String(testECSCluster),
		Task:        aws.String(testECSTaskARN),
		Container:   aws.String(testECSContainerA),
		Command:     aws.String("/bin/sh"),
		Interactive: true,
	})
	if err != nil {
		t.Fatalf("ExecuteCommand (2nd): %v", err)
	}
	if aws.ToString(out2.Session.SessionId) != aws.ToString(out.Session.SessionId) {
		t.Errorf("non-deterministic session id: got %q then %q",
			aws.ToString(out.Session.SessionId), aws.ToString(out2.Session.SessionId))
	}
}

func TestECSMockExecuteCommand_ExecDisabledReturnsError(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	_, err := client.ExecuteCommand(ctx, &ecssdk.ExecuteCommandInput{
		Cluster:     aws.String(testECSCluster),
		Task:        aws.String(testECSTaskARN2), // exec disabled
		Container:   aws.String(testECSContainerA),
		Command:     aws.String("/bin/sh"),
		Interactive: true,
	})
	if err == nil {
		t.Fatal("ExecuteCommand on exec-disabled task should return an error")
	}
}

func TestECSMockExecuteCommand_UnknownTaskReturnsError(t *testing.T) {
	world := ecsWorld(t)
	client := ecsTestClient(t, world)
	ctx := context.Background()

	_, err := client.ExecuteCommand(ctx, &ecssdk.ExecuteCommandInput{
		Cluster:     aws.String(testECSCluster),
		Task:        aws.String("arn:aws:ecs:us-east-1:123:task/cluster/unknown"),
		Command:     aws.String("/bin/sh"),
		Interactive: true,
	})
	if err == nil {
		t.Fatal("ExecuteCommand on unknown task should return an error")
	}
}

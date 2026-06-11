package testworld

// Smithy-fidelity round-trips for the SSM session operations: the REAL
// generated ssm client drives the mock, so the generated awsJson1.1
// deserializers prove the wire shapes match the smithy model. The websocket
// session protocol is deliberately NOT covered — the plugin handoff that
// consumes the StartSession payload is live-tier/manual (see mock_ssm.go).

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/aws/smithy-go"
)

// ssmWorld is a list-basic world extended with SSM fixtures: the first two
// oracle identifiers are SSM-managed (one Online, one ConnectionLost), the
// rest are not.
func ssmWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 3, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(world.Oracle.Identifiers) < 2 {
		t.Fatalf("list-basic world has %d identifiers, want >= 2", len(world.Oracle.Identifiers))
	}
	region := world.Regions[0]
	world.SSMInstances = []SSMInstanceFixture{
		{Region: region, InstanceID: world.Oracle.Identifiers[0], PingStatus: "Online", PlatformName: "Amazon Linux", AgentVersion: "3.3.0.0"},
		{Region: region, InstanceID: world.Oracle.Identifiers[1], PingStatus: "ConnectionLost"},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "ssm")
	return world
}

func ssmTestClient(t *testing.T, world World) *ssm.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return ssm.New(ssm.Options{Region: world.Regions[0], Credentials: creds, BaseEndpoint: aws.String(server.URL)})
}

func TestMockServerModelsDescribeInstanceInformation(t *testing.T) {
	world := ssmWorld(t)
	client := ssmTestClient(t, world)
	ctx := context.Background()

	managed := world.SSMInstances[0]
	out, err := client.DescribeInstanceInformation(ctx, &ssm.DescribeInstanceInformationInput{
		Filters: []ssmtypes.InstanceInformationStringFilter{{
			Key:    aws.String("InstanceIds"),
			Values: []string{managed.InstanceID},
		}},
	})
	if err != nil {
		t.Fatalf("DescribeInstanceInformation: %v", err)
	}
	if len(out.InstanceInformationList) != 1 {
		t.Fatalf("got %d records, want 1", len(out.InstanceInformationList))
	}
	info := out.InstanceInformationList[0]
	if aws.ToString(info.InstanceId) != managed.InstanceID {
		t.Errorf("InstanceId = %q, want %q", aws.ToString(info.InstanceId), managed.InstanceID)
	}
	if info.PingStatus != ssmtypes.PingStatusOnline {
		t.Errorf("PingStatus = %q, want the generated Online enum", info.PingStatus)
	}
	if info.ResourceType != ssmtypes.ResourceTypeEc2Instance {
		t.Errorf("ResourceType = %q, want the generated EC2Instance enum", info.ResourceType)
	}
	if aws.ToString(info.PlatformName) != managed.PlatformName {
		t.Errorf("PlatformName = %q, want %q", aws.ToString(info.PlatformName), managed.PlatformName)
	}

	// An unmanaged instance yields an empty list, not an error — that absence
	// is what the app's managed check keys on.
	unmanaged, err := client.DescribeInstanceInformation(ctx, &ssm.DescribeInstanceInformationInput{
		Filters: []ssmtypes.InstanceInformationStringFilter{{
			Key:    aws.String("InstanceIds"),
			Values: []string{world.Oracle.Identifiers[len(world.Oracle.Identifiers)-1]},
		}},
	})
	if err != nil {
		t.Fatalf("DescribeInstanceInformation (unmanaged): %v", err)
	}
	if len(unmanaged.InstanceInformationList) != 0 {
		t.Errorf("unmanaged lookup returned %d records, want 0", len(unmanaged.InstanceInformationList))
	}
}

func TestMockServerModelsStartSession(t *testing.T) {
	world := ssmWorld(t)
	client := ssmTestClient(t, world)
	ctx := context.Background()
	target := world.SSMInstances[0].InstanceID

	// Shell session: no document name (the service default).
	shell, err := client.StartSession(ctx, &ssm.StartSessionInput{Target: aws.String(target)})
	if err != nil {
		t.Fatalf("StartSession (shell): %v", err)
	}
	if aws.ToString(shell.SessionId) == "" || aws.ToString(shell.TokenValue) == "" {
		t.Fatalf("shell session payload incomplete: %#v", shell)
	}
	wantPrefix := "wss://ssmmessages." + world.Regions[0] + ".amazonaws.com/v1/data-channel/"
	if !strings.HasPrefix(aws.ToString(shell.StreamUrl), wantPrefix) {
		t.Errorf("StreamUrl = %q, want the documented data-channel prefix %q", aws.ToString(shell.StreamUrl), wantPrefix)
	}

	// Port forwarding: the AWS-StartPortForwardingSession document with its
	// required parameters.
	forward, err := client.StartSession(ctx, &ssm.StartSessionInput{
		Target:       aws.String(target),
		DocumentName: aws.String("AWS-StartPortForwardingSession"),
		Parameters: map[string][]string{
			"portNumber":      {"80"},
			"localPortNumber": {"8080"},
		},
	})
	if err != nil {
		t.Fatalf("StartSession (port forward): %v", err)
	}
	if aws.ToString(forward.SessionId) == aws.ToString(shell.SessionId) {
		t.Error("shell and port-forward sessions minted the same session id")
	}

	// Repeating a request mints the same deterministic payload.
	again, err := client.StartSession(ctx, &ssm.StartSessionInput{Target: aws.String(target)})
	if err != nil {
		t.Fatalf("StartSession (repeat): %v", err)
	}
	if aws.ToString(again.SessionId) != aws.ToString(shell.SessionId) {
		t.Error("repeated StartSession minted a different session id; call-shape assertions need determinism")
	}
}

func TestMockServerStartSessionRejectsUnmanagedAndUnmodeled(t *testing.T) {
	world := ssmWorld(t)
	client := ssmTestClient(t, world)
	ctx := context.Background()

	// Unmanaged target: the service-shaped TargetNotConnected error, decoded
	// by the generated client as a typed API error.
	_, err := client.StartSession(ctx, &ssm.StartSessionInput{
		Target: aws.String(world.Oracle.Identifiers[len(world.Oracle.Identifiers)-1]),
	})
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "TargetNotConnected" {
		t.Fatalf("unmanaged StartSession error = %v, want TargetNotConnected", err)
	}

	// Port forwarding without the document's required parameters fails.
	_, err = client.StartSession(ctx, &ssm.StartSessionInput{
		Target:       aws.String(world.SSMInstances[0].InstanceID),
		DocumentName: aws.String("AWS-StartPortForwardingSession"),
	})
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "ValidationException" {
		t.Fatalf("parameterless port-forward error = %v, want ValidationException", err)
	}
}

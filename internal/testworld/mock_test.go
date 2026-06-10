package testworld

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

func TestMockServerSpeaksModeledAWSProtocols(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 11, Profile: ProfileDetailHeavy, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)

	endpoint := server.URL
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	ctx := context.Background()

	stsClient := sts.New(sts.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})
	identity, err := stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		t.Fatalf("GetCallerIdentity: %v", err)
	}
	if got := aws.ToString(identity.Account); got != world.Accounts[0].ID {
		t.Fatalf("account = %q, want %q", got, world.Accounts[0].ID)
	}

	cfnClient := cloudformation.New(cloudformation.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})
	typesOut, err := cfnClient.ListTypes(ctx, &cloudformation.ListTypesInput{})
	if err != nil {
		t.Fatalf("ListTypes: %v", err)
	}
	if len(typesOut.TypeSummaries) != len(world.ResourceTypes) {
		t.Fatalf("type summaries = %d, want %d", len(typesOut.TypeSummaries), len(world.ResourceTypes))
	}
	describeOut, err := cfnClient.DescribeType(ctx, &cloudformation.DescribeTypeInput{TypeName: aws.String(world.Oracle.ActiveType)})
	if err != nil {
		t.Fatalf("DescribeType: %v", err)
	}
	if aws.ToString(describeOut.Schema) == "" {
		t.Fatal("DescribeType returned empty schema")
	}

	ccClient := cloudcontrol.New(cloudcontrol.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})
	listOut, err := ccClient.ListResources(ctx, &cloudcontrol.ListResourcesInput{TypeName: aws.String(world.Oracle.ActiveType)})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(listOut.ResourceDescriptions) != len(world.Oracle.IdentifiersByKey["mock-us-east-1"]) {
		t.Fatalf("resource descriptions = %d, want %d", len(listOut.ResourceDescriptions), len(world.Oracle.IdentifiersByKey["mock-us-east-1"]))
	}
	first := listOut.ResourceDescriptions[0]
	detailOut, err := ccClient.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(world.Oracle.ActiveType),
		Identifier: first.Identifier,
	})
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}
	if detailOut.ResourceDescription == nil || aws.ToString(detailOut.ResourceDescription.Identifier) != aws.ToString(first.Identifier) {
		t.Fatalf("detail output = %#v, want identifier %s", detailOut.ResourceDescription, aws.ToString(first.Identifier))
	}

	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if !report.Passed() {
		t.Fatalf("call report did not pass: %#v", report)
	}
}

func TestCheckCallsReportsMissingUnexpectedAndUnmatched(t *testing.T) {
	world := World{
		AWSMock: AWSMock{
			AllowedServices: []string{"cloudcontrol"},
			ExpectedCalls:   []ExpectedCall{{Service: "cloudcontrol", Operation: "ListResources", Min: 2}},
		},
	}
	calls := []CallRecord{{
		Service:   "cloudcontrol",
		Operation: "ListResources",
		Matched:   true,
	}, {
		Service:   "s3",
		Operation: "ListBuckets",
		Matched:   false,
	}}
	report := CheckCalls(world, calls)
	if report.Passed() {
		t.Fatal("report passed unexpectedly")
	}
	if len(report.Missing) != 1 || len(report.UnexpectedServices) != 1 || len(report.Unmatched) != 1 {
		t.Fatalf("report = %#v, want missing, unexpected, and unmatched entries", report)
	}
}

func TestLoadCallsReadsJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	if err := os.WriteFile(path, []byte("{\"service\":\"sts\",\"operation\":\"GetCallerIdentity\",\"matched\":true}\n{\"service\":\"cloudcontrol\",\"operation\":\"ListResources\",\"matched\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls, err := LoadCalls(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls length = %d, want 2", len(calls))
	}
}

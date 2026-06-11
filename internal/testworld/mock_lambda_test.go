package testworld

// Smithy-fidelity round-trips for Lambda:Invoke: the REAL generated lambda
// client drives the mock, so the generated restJson1 deserializers prove the
// wire shapes (path routing, request headers, response headers, body) match
// the smithy model. The websocket invocation data channel is NOT modeled —
// the mock returns a deterministic echo payload and a fixture log tail.

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/smithy-go"
)

// lambdaWorld is a list-basic world extended with Lambda function fixtures.
func lambdaWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 7, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.LambdaFunctions = []LambdaFunctionFixture{
		{Region: region, FunctionName: "my-test-fn", ExecutedVersion: "$LATEST"},
		{Region: region, FunctionName: "my-error-fn", FunctionError: "Handled"},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "lambda")
	return world
}

func lambdaTestClient(t *testing.T, world World) *lambda.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return lambda.New(lambda.Options{Region: world.Regions[0], Credentials: creds, BaseEndpoint: aws.String(server.URL)})
}

func TestMockServerModelsLambdaInvoke(t *testing.T) {
	world := lambdaWorld(t)
	client := lambdaTestClient(t, world)
	ctx := context.Background()
	fn := world.LambdaFunctions[0]

	payload := []byte(`{"hello":"world"}`)
	out, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(fn.FunctionName),
		Payload:        payload,
		InvocationType: lambdatypes.InvocationTypeRequestResponse,
		LogType:        lambdatypes.LogTypeTail,
	})
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if out.StatusCode != 200 {
		t.Errorf("StatusCode = %d, want 200", out.StatusCode)
	}
	// Response payload echoes the request.
	if string(out.Payload) != string(payload) {
		t.Errorf("Payload = %q, want %q", out.Payload, payload)
	}
	// ExecutedVersion is set from the fixture.
	if aws.ToString(out.ExecutedVersion) != fn.ExecutedVersion {
		t.Errorf("ExecutedVersion = %q, want %q", aws.ToString(out.ExecutedVersion), fn.ExecutedVersion)
	}
	// LogResult is populated and decodable.
	if out.LogResult == nil || aws.ToString(out.LogResult) == "" {
		t.Fatal("LogResult is empty; RequestResponse with Tail should populate it")
	}
	decoded, err := base64.StdEncoding.DecodeString(aws.ToString(out.LogResult))
	if err != nil {
		t.Fatalf("base64-decode LogResult: %v", err)
	}
	if !strings.Contains(string(decoded), "REPORT") {
		t.Errorf("decoded log tail missing REPORT line: %q", decoded)
	}
	// FunctionError is absent for a success.
	if out.FunctionError != nil {
		t.Errorf("FunctionError = %q, want nil for success", aws.ToString(out.FunctionError))
	}
}

func TestMockServerModelsLambdaInvokeEventAsync(t *testing.T) {
	world := lambdaWorld(t)
	client := lambdaTestClient(t, world)
	ctx := context.Background()
	fn := world.LambdaFunctions[0]

	out, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(fn.FunctionName),
		Payload:        []byte(`{}`),
		InvocationType: lambdatypes.InvocationTypeEvent,
	})
	if err != nil {
		t.Fatalf("Event Invoke: %v", err)
	}
	// Event invocations return 202 with no payload or log tail.
	if out.StatusCode != 202 {
		t.Errorf("StatusCode = %d, want 202", out.StatusCode)
	}
	if len(out.Payload) != 0 {
		t.Errorf("Payload = %q, want empty for Event invocation", out.Payload)
	}
	if out.LogResult != nil {
		t.Errorf("LogResult = %q, want nil for Event invocation", aws.ToString(out.LogResult))
	}
}

func TestMockServerModelsLambdaInvokeFunctionError(t *testing.T) {
	world := lambdaWorld(t)
	client := lambdaTestClient(t, world)
	ctx := context.Background()
	errFn := world.LambdaFunctions[1] // FunctionError = "Handled"

	out, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(errFn.FunctionName),
		Payload:        []byte(`{}`),
		InvocationType: lambdatypes.InvocationTypeRequestResponse,
	})
	// A FunctionError is NOT an SDK error — lambda:Invoke returns HTTP 200
	// with X-Amz-Function-Error set; the SDK returns the output, not an error.
	if err != nil {
		t.Fatalf("Invoke with FunctionError returned SDK error: %v", err)
	}
	if out.StatusCode != 200 {
		t.Errorf("StatusCode = %d, want 200 even for FunctionError", out.StatusCode)
	}
	if aws.ToString(out.FunctionError) != errFn.FunctionError {
		t.Errorf("FunctionError = %q, want %q", aws.ToString(out.FunctionError), errFn.FunctionError)
	}
}

func TestMockServerModelsLambdaInvokeUnknownFunction(t *testing.T) {
	world := lambdaWorld(t)
	client := lambdaTestClient(t, world)
	ctx := context.Background()

	_, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName: aws.String("no-such-function"),
		Payload:      []byte(`{}`),
	})
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "ResourceNotFoundException" {
		t.Fatalf("unknown function error = %v, want ResourceNotFoundException", err)
	}
}

func TestMockServerLambdaInvokeIsRepeatableDeterministic(t *testing.T) {
	world := lambdaWorld(t)
	client := lambdaTestClient(t, world)
	ctx := context.Background()
	fn := world.LambdaFunctions[0]

	payload := []byte(`{"repeat":true}`)
	first, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(fn.FunctionName),
		Payload:        payload,
		InvocationType: lambdatypes.InvocationTypeRequestResponse,
		LogType:        lambdatypes.LogTypeTail,
	})
	if err != nil {
		t.Fatalf("first invoke: %v", err)
	}
	second, err := client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(fn.FunctionName),
		Payload:        payload,
		InvocationType: lambdatypes.InvocationTypeRequestResponse,
		LogType:        lambdatypes.LogTypeTail,
	})
	if err != nil {
		t.Fatalf("second invoke: %v", err)
	}
	// Log result is deterministic per function (does not change between calls).
	if aws.ToString(first.LogResult) != aws.ToString(second.LogResult) {
		t.Error("repeated Invoke minted different LogResult values; call-shape assertions need determinism")
	}
}

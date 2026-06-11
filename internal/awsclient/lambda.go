package awsclient

// Lambda invocation seam: the InvokeFunction call that the invoke flow issues
// against one AWS::Lambda::Function row. The response payload, log tail, and
// execution metadata are returned as a single InvokeResult so callers work
// with domain values rather than the SDK output struct directly.

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
)

// InvocationType selects how Lambda executes the function.
type InvocationType string

const (
	// InvocationTypeRequestResponse waits for execution to complete and returns
	// the response payload. LogType=Tail is applied and the last 4 KB of the
	// function log is returned as LogResult.
	InvocationTypeRequestResponse InvocationType = "RequestResponse"

	// InvocationTypeEvent triggers asynchronous invocation: Lambda queues the
	// event and returns immediately with status 202. No payload or log is
	// returned.
	InvocationTypeEvent InvocationType = "Event"
)

// InvokeRequest parameterizes one lambda:Invoke call.
type InvokeRequest struct {
	FunctionName   string
	Payload        []byte
	InvocationType InvocationType
}

// InvokeResult carries the parsed outcome of a synchronous lambda invocation.
// For Event invocations, Payload and LogTail are always empty and StatusCode
// is 202 on success.
type InvokeResult struct {
	// StatusCode is the HTTP status code Lambda returned (200 for sync
	// success, 202 for async, 4xx/5xx for handled/unhandled errors).
	StatusCode int
	// FunctionError is non-empty when Lambda executed but the function itself
	// returned an error (the two values are "Handled" and "Unhandled").
	FunctionError string
	// ExecutedVersion is the function version that handled the invocation.
	ExecutedVersion string
	// Payload is the raw response body (may be a JSON error shape on error).
	Payload []byte
	// LogTail is the base64-decoded last ≤4 KB of the function's execution
	// log, populated for RequestResponse invocations only.
	LogTail string
}

// LambdaInvoker invokes one Lambda function.
type LambdaInvoker interface {
	InvokeFunction(ctx context.Context, req InvokeRequest) (InvokeResult, error)
}

// LambdaClient is the production LambdaInvoker over an SDK Lambda client.
type LambdaClient struct{ Lambda *lambda.Client }

func (c LambdaClient) InvokeFunction(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	invType := lambdatypes.InvocationTypeRequestResponse
	if req.InvocationType == InvocationTypeEvent {
		invType = lambdatypes.InvocationTypeEvent
	}
	input := &lambda.InvokeInput{
		FunctionName:   aws.String(req.FunctionName),
		Payload:        req.Payload,
		InvocationType: invType,
	}
	// Request the tail log only for synchronous invocations.
	if invType == lambdatypes.InvocationTypeRequestResponse {
		input.LogType = lambdatypes.LogTypeTail
	}

	out, err := c.Lambda.Invoke(ctx, input)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("invoke %s: %w", req.FunctionName, err)
	}

	result := InvokeResult{
		StatusCode:      int(out.StatusCode),
		FunctionError:   aws.ToString(out.FunctionError),
		ExecutedVersion: aws.ToString(out.ExecutedVersion),
		Payload:         out.Payload,
	}
	if out.LogResult != nil {
		raw, decErr := base64.StdEncoding.DecodeString(aws.ToString(out.LogResult))
		if decErr == nil {
			result.LogTail = string(raw)
		}
	}
	return result, nil
}

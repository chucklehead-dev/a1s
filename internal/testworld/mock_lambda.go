package testworld

// Lambda invoke modeling for the mock.
//
// Lambda:Invoke uses restJson1 with HTTP path routing:
//   POST /2015-03-31/functions/{FunctionName}/invocations
// Request header X-Amz-Invocation-Type carries "RequestResponse" or "Event".
// Request header X-Amz-Log-Type carries "Tail" for RequestResponse.
// Response headers carry X-Amz-Executed-Version, X-Amz-Function-Error
// (set when LambdaFunctionFixture.FunctionError is non-empty), and
// X-Amz-Log-Result (base64-encoded log tail for RequestResponse).
// The response body is the raw payload.
//
// The mock echoes the request payload as the response payload so
// integration tests can assert on a deterministic value. FunctionError
// can be shaped via LambdaFunctionFixture.FunctionError. LogResult is a
// deterministic fixture line per function.
//
// The real lambda.Client round-trips in mock_lambda_test.go are the
// smithy-fidelity gate.

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
)

const lambdaInvokePath = "/2015-03-31/functions/"
const lambdaInvokeSuffix = "/invocations"

// routeLambdaInvoke returns the FunctionName when the request path matches
// the Lambda Invoke REST route; returns ("", false) otherwise.
func routeLambdaInvoke(r *http.Request) (string, bool) {
	path := r.URL.Path
	if !strings.HasPrefix(path, lambdaInvokePath) {
		return "", false
	}
	rest := path[len(lambdaInvokePath):]
	if !strings.HasSuffix(rest, lambdaInvokeSuffix) {
		return "", false
	}
	name := rest[:len(rest)-len(lambdaInvokeSuffix)]
	if name == "" {
		return "", false
	}
	return name, true
}

// invokeLambda handles POST /2015-03-31/functions/{FunctionName}/invocations.
// It echoes the request payload as the response, sets the response headers to
// mirror the real Lambda wire format, and shapes errors from
// LambdaFunctionFixture.FunctionError.
func (s *MockServer) invokeLambda(w http.ResponseWriter, world World, region string, r *http.Request, functionName string) (int, string) {
	if errFixture, ok := s.mockError("lambda", "Invoke", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}

	// Look up the function in the world; an unknown function returns a typed error.
	var fn *LambdaFunctionFixture
	for i := range world.LambdaFunctions {
		if world.LambdaFunctions[i].Region != "" && world.LambdaFunctions[i].Region != region {
			continue
		}
		if world.LambdaFunctions[i].FunctionName == functionName {
			fn = &world.LambdaFunctions[i]
			break
		}
	}
	if fn == nil {
		writeAWSJSONError(w, http.StatusNotFound, "ResourceNotFoundException", "Function not found: arn:aws:lambda:"+region+":000000000000:function:"+functionName)
		return http.StatusNotFound, "lambda function not found: " + functionName
	}

	// Read the request payload.
	payload, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if len(payload) == 0 {
		payload = []byte("{}")
	}

	// Determine the invocation type from the header.
	invType := r.Header.Get("X-Amz-Invocation-Type")
	if invType == "" {
		invType = "RequestResponse"
	}
	logType := r.Header.Get("X-Amz-Log-Type")

	// Build the response.
	version := fn.ExecutedVersion
	if version == "" {
		version = "$LATEST"
	}
	w.Header().Set("X-Amz-Executed-Version", version)
	if fn.FunctionError != "" {
		w.Header().Set("X-Amz-Function-Error", fn.FunctionError)
	}

	// For RequestResponse, attach a deterministic log tail.
	if invType == "RequestResponse" && logType == "Tail" {
		logLine := "REPORT RequestId: mock-req-" + deterministicSuffix(region+"|"+functionName) +
			"\tDuration: 1.00 ms\tBilled Duration: 1 ms\tMemory Size: 128 MB\tMax Memory Used: 64 MB\n"
		w.Header().Set("X-Amz-Log-Result", base64.StdEncoding.EncodeToString([]byte(logLine)))
	}

	// Event invocations return 202 with no body; RequestResponse returns 200.
	if invType == "Event" {
		w.WriteHeader(http.StatusAccepted)
		if s.ingest != nil {
			s.ingest.afterLambdaInvoke(s, region, functionName)
		}
		return http.StatusAccepted, ""
	}

	// Echo the request payload as the response payload.
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
	if s.ingest != nil {
		s.ingest.afterLambdaInvoke(s, region, functionName)
	}
	return http.StatusOK, ""
}

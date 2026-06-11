package testworld

// Secrets Manager operations: GetSecretValue, DescribeSecret.
// Protocol: awsQuery / JSON (the signing name is "secretsmanager";
// X-Amz-Target: secretsmanager.<Operation>).
//
// Key derivation: every response map key below is the exact JSON field name
// from the generated aws-sdk-go-v2 deserializers (deserializers.go in the
// secretsmanager package). The real secretsmanager.Client round-trips in
// mock_secrets_test.go are the Smithy fidelity gate.
//
// SECURITY: seeded values are FAKE (e.g., "REDACTED-DEMO"). Never seed a
// real credential. Tests must assert on structure, not value content.

import (
	"fmt"
	"net/http"
)

// secretsManagerGetSecretValue serves secretsmanager.GetSecretValue.
// Returns a JSON body with SecretString (or indicates binary via BinaryLen).
// The value in the fixture is FAKE — never a real secret.
func (s *MockServer) secretsManagerGetSecretValue(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("secretsmanager", "GetSecretValue", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	secretID := valueString(params, "SecretId")
	fixture := findSecretsFixture(world, region, secretID)
	if fixture == nil {
		writeAWSJSONError(w, http.StatusBadRequest,
			"ResourceNotFoundException",
			fmt.Sprintf("Secrets Manager can't find the specified secret: %s", secretID))
		return http.StatusBadRequest, "secrets not found " + secretID
	}
	resp := map[string]any{
		"ARN":       "arn:aws:secretsmanager:" + region + ":123456789012:secret:" + fixture.SecretID,
		"Name":      fixture.SecretID,
		"VersionId": fixture.VersionID,
	}
	if fixture.IsBinary {
		// Binary secrets: respond with an empty/placeholder BinaryLen note.
		// We don't send actual bytes — the mock just indicates binary.
		// The SDK maps the response field "SecretBinary" to a []byte.
		// We encode a small synthetic binary (BinaryLen bytes of zeros).
		// This is sufficient for the round-trip fidelity gate.
		binaryB64 := fakeBinaryBase64(fixture.BinaryLen)
		resp["SecretBinary"] = binaryB64
	} else {
		// FAKE value: never a real secret.
		resp["SecretString"] = fixture.Value
	}
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// secretsManagerDescribeSecret serves secretsmanager.DescribeSecret.
func (s *MockServer) secretsManagerDescribeSecret(w http.ResponseWriter, world World, region string, params map[string]any) (int, string) {
	if errFixture, ok := s.mockError("secretsmanager", "DescribeSecret", scopeID(region), region, ""); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	secretID := valueString(params, "SecretId")
	fixture := findSecretsFixture(world, region, secretID)
	if fixture == nil {
		writeAWSJSONError(w, http.StatusBadRequest,
			"ResourceNotFoundException",
			fmt.Sprintf("Secrets Manager can't find the specified secret: %s", secretID))
		return http.StatusBadRequest, "secrets not found " + secretID
	}
	resp := map[string]any{
		"ARN":  "arn:aws:secretsmanager:" + region + ":123456789012:secret:" + fixture.SecretID,
		"Name": fixture.SecretID,
	}
	writeAWSJSON(w, resp)
	return http.StatusOK, ""
}

// findSecretsFixture looks up a secret by secretID (name or ARN) in the
// world's SecretsManager fixtures for the given region.
func findSecretsFixture(world World, region, secretID string) *SecretsManagerFixture {
	for i := range world.SecretsManager {
		f := &world.SecretsManager[i]
		if f.Region != region {
			continue
		}
		if f.SecretID == secretID {
			return f
		}
		// Also match by ARN suffix.
		arn := "arn:aws:secretsmanager:" + region + ":123456789012:secret:" + f.SecretID
		if secretID == arn {
			return f
		}
	}
	return nil
}

// fakeBinaryBase64 returns a base64-encoded string of n zero-bytes.
// Used only for binary-secret mock responses (Smithy fidelity gate).
func fakeBinaryBase64(n int) string {
	if n <= 0 {
		n = 8
	}
	b := make([]byte, n)
	// base64 encode without import: use a simple manual encoding.
	// The SDK will base64-decode the JSON string to []byte.
	const table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	out := make([]byte, 0, (n+2)/3*4)
	for i := 0; i < n; i += 3 {
		var v uint32
		remaining := n - i
		if remaining >= 1 {
			v |= uint32(b[i]) << 16
		}
		if remaining >= 2 {
			v |= uint32(b[i+1]) << 8
		}
		if remaining >= 3 {
			v |= uint32(b[i+2])
		}
		out = append(out, table[(v>>18)&0x3f], table[(v>>12)&0x3f])
		if remaining >= 2 {
			out = append(out, table[(v>>6)&0x3f])
		} else {
			out = append(out, '=')
		}
		if remaining >= 3 {
			out = append(out, table[v&0x3f])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}

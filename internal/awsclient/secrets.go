package awsclient

// Secrets Manager seam: the operations the svc/secrets cluster issues.
// Interface is narrow — only what the reveal flow needs. The secret VALUE
// is never cached in the adapter: every call fetches fresh from AWS.
// Keys and shapes derive from generated aws-sdk-go-v2 types; the Smithy
// fidelity gate is the real secretsmanager.Client round-trips in
// internal/testworld/mock_secrets_test.go.
//
// SECURITY INVARIANTS (non-negotiable):
//   - GetSecretValue result is not logged, not written to disk, not cached.
//   - SecretBinary payloads are noted as "binary, N bytes" and not decoded.
//   - These invariants are documented in the svc/secrets package and
//     enforced by the cluster's view model (value cleared on close, never
//     in golden files, never in the fetch cache).

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	smsdk "github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// SecretValueResult holds the result of a GetSecretValue call. Exactly one
// of StringValue or BinaryLen is meaningful; the other is zero. BinaryLen
// is the byte-count of a binary secret — the bytes themselves are never
// returned to the UI layer.
//
// The value MUST NOT be logged, written to disk, or put in golden files.
// It is held in memory only for the duration of the open reveal view.
type SecretValueResult struct {
	// SecretID is the identifier (name or ARN) that was queried.
	SecretID string
	// VersionID is the version returned by the API.
	VersionID string
	// IsString is true when the secret value is a string (SecretString field
	// is populated in the API response). False means binary.
	IsString bool
	// StringValue is the raw string value. Only meaningful when IsString.
	// NEVER log this field. NEVER write it to disk. NEVER put in a golden.
	StringValue string
	// BinaryLen is the byte count when the secret is binary. The actual bytes
	// are discarded immediately after length measurement.
	BinaryLen int
}

// SecretsValueFetcher fetches a secret's current value from Secrets Manager.
// This is the only operation the svc/secrets cluster needs.
type SecretsValueFetcher interface {
	// GetSecretValue fetches the current secret value for secretID (name or ARN).
	// The returned SecretValueResult must not be logged or persisted.
	GetSecretValue(ctx context.Context, secretID string) (SecretValueResult, error)
}

// SecretsClient is the production adapter implementing SecretsValueFetcher.
// It wraps *smsdk.Client (the generated SDK client).
type SecretsClient struct{ SM *smsdk.Client }

var _ SecretsValueFetcher = SecretsClient{}

// GetSecretValue fetches the secret value. SecretBinary payloads are measured
// for length then discarded; only SecretString is returned to the caller.
func (c SecretsClient) GetSecretValue(ctx context.Context, secretID string) (SecretValueResult, error) {
	out, err := c.SM.GetSecretValue(ctx, &smsdk.GetSecretValueInput{
		SecretId: aws.String(secretID),
	})
	if err != nil {
		return SecretValueResult{}, err
	}
	result := SecretValueResult{
		SecretID:  secretID,
		VersionID: aws.ToString(out.VersionId),
	}
	if out.SecretString != nil {
		result.IsString = true
		result.StringValue = aws.ToString(out.SecretString)
	} else if out.SecretBinary != nil {
		result.IsString = false
		result.BinaryLen = len(out.SecretBinary)
		// Binary bytes are intentionally NOT stored in the result —
		// only the length is kept so the UI can say "binary, N bytes".
	}
	return result, nil
}

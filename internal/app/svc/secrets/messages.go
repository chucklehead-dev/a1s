package secrets

// Async result messages for the Secrets Manager reveal surface.
//
// All result messages carry Gen so handlers can drop results that arrive
// after the reveal was closed or superseded (the standard stale-guard recipe
// from docs/ARCHITECTURE.md).
//
// SECURITY: RevealResultMsg carries the secret value in memory. It MUST NOT
// be logged, written to disk, or put in test golden files.

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// RevealResultMsg delivers the GetSecretValue outcome.
//
// SECURITY: The Value field carries the secret. Never log this message.
// Never persist it. The handler zeroes the field after consuming it.
type RevealResultMsg struct {
	Gen    int
	Result awsclient.SecretValueResult
	Err    error
}

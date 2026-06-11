package secrets

// Async command constructors for the Secrets Manager reveal cluster.
// Each constructor launches a goroutine that runs the AWS call and wraps the
// result in the appropriate message type. The Gen parameter rides on the
// message so the handler can detect stale results.
//
// SECURITY: FetchSecretValueCmd passes the result through RevealResultMsg.
// The value must not be logged inside the goroutine.

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// FetchSecretValueCmd launches GetSecretValue and returns the result as
// RevealResultMsg. The Gen is embedded in the message so the handler can
// drop stale deliveries.
//
// SECURITY: the result value is not logged inside this function.
func FetchSecretValueCmd(fetcher awsclient.SecretsValueFetcher, gen int, secretID string) tea.Cmd {
	return func() tea.Msg {
		result, err := fetcher.GetSecretValue(context.Background(), secretID)
		return RevealResultMsg{Gen: gen, Result: result, Err: err}
	}
}

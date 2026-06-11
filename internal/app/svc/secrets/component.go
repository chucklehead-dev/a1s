// Package secrets is the Secrets Manager value-viewer cluster. It implements
// the Secrets Manager surface from service-wave-design.md §4.6: a confirm
// gate ("reveal secret value? it will display in the terminal") followed by
// GetSecretValue, with the value displayed in a read-only detail view.
//
// Architecture:
//   - Host is the tiny compile-asserted facade for app-effect writes.
//   - Session carries construction-stable deps (resolved fetcher, keys,
//     styles). The cluster never holds *model or *awsSession directly.
//   - Component embeds Session + RevealScreen and is embedded once in *model.
//   - Async results carry Gen; mismatched results are dropped (stale guard).
//
// SECURITY INVARIANTS (non-negotiable):
//   - The secret value is held in RevealScreen.value ONLY while the overlay
//     is open. It is cleared on Close (generation bump, value zeroed).
//   - The value is NEVER logged (no debug log of the value field).
//   - The value is NEVER written to disk, the fetch cache, or golden files.
//   - Tests assert on structure/masking only, never on real values.
//   - SecretBinary payloads surface as "binary, N bytes" — the raw bytes
//     are discarded in internal/awsclient/secrets.go before reaching here.
//
// These invariants are captured in the SensitiveMaterialIsolation @guidance
// in specs/a1s.allium (§ Secrets Manager) and enforced by inspection of
// every code path that touches RevealScreen.value.
package secrets

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type that triggers the
// Secrets Manager reveal action.
const TargetTypeName = "AWS::SecretsManager::Secret"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Reveal  RevealScreen
}

// Session carries the cluster's construction-stable dependencies. The fetcher
// is resolved app-side at open time from the row's origin scope and stored
// here for the lifetime of one reveal session.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles

	// Fetcher is set by the ServiceAction Factory before OpenReveal is called.
	Fetcher awsclient.SecretsValueFetcher
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value reveal state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
		Reveal:  NewRevealScreen(),
	}
}

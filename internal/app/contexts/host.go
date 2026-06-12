package contexts

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// Overlay names the cluster's overlay surfaces; the host maps them onto its
// own overlay enum.
type Overlay int

const (
	OverlayNone Overlay = iota
	// OverlayContextTable interposes the scope table over the current screen
	// (the credential challenge's SSO authorization path uses it).
	OverlayContextTable
	// OverlayCredentialPrompt is the MFA / expired-SSO challenge modal.
	OverlayCredentialPrompt
	// OverlayCredentialEncryption is the first-use passphrase modal.
	OverlayCredentialEncryption
)

// SurfaceToken opaquely captures an app (screen, overlay) pair so the
// credential prompt and encryption modal can restore the surface they
// interposed over. Only the host constructs and interprets it.
type SurfaceToken struct{ state, overlay int }

// NewSurfaceToken is called by the host to capture the current surface.
func NewSurfaceToken(state, overlay int) SurfaceToken {
	return SurfaceToken{state: state, overlay: overlay}
}

// Parts returns the captured (state, overlay) pair for the host to restore.
func (t SurfaceToken) Parts() (state, overlay int) { return t.state, t.overlay }

// Host is the contexts cluster's narrow facade onto the app. Unlike
// mutate.Host it does NOT embed browse.Host: contexts precedes browsing and
// drives no browse components. Seventeen methods — two over the ≤15
// discipline, accepted deliberately: ActivateTarget already absorbs three
// former model touches, FinishScopeDelete the whole post-delete teardown, and
// Status() is the accepted read (see below); folding more would trade clarity
// for a count. Cross-cluster status reads (activity text,
// text-entry focus, mode checks) are exported Component/screen methods read
// directly by the shell instead — cmd/a1s → contexts is the free direction.
type Host interface {
	// ---- live config: the cluster WRITES config, so access must be live ----
	Config() *config.Config
	ApplyConfigMutation(mutate func(*config.Config)) []string
	PersistConfig()
	SaveCreds(creds config.Creds) error

	// ---- credential store / encryption gate ----
	CredentialEncryptionReady() bool
	SetCredentialPassphrase(passphrase string) error

	// ---- status & spinner ----
	// Status reads the current status line — the cluster's flows avoid
	// clobbering a warning a deeper activation path just set. (The 17th
	// method; recorded as facade pressure for the carve's final report.)
	Status() string
	SetStatus(status string)
	SetBusy(busy bool) tea.Cmd
	SpinnerView() string

	// ---- navigation / surfaces ----
	OpenSurface(o Overlay) SurfaceToken
	RestoreSurface(t SurfaceToken)
	GoBack() tea.Cmd

	// ---- runtime wiring: awsSession and the activation ladder stay app-side ----
	ActivateTarget(ref config.ScopeRef, typeName string, persist bool, fallbackStatus string) tea.Cmd
	ActiveTypeName() string
	RegionRuntime(id config.RegionScopeID) *RegionRuntime
	FinishScopeDelete(removedActive, modifiedActiveGroup bool) tea.Cmd

	// ---- types table: catalogue assembly + selection routing stay app-side ----
	// TypeCatalog returns the full known-type catalogue assembled from already
	// cached data (global type list, per-scope enabled lists, type-description
	// cache) — no AWS calls. SelectType makes typeName the active type and opens
	// the resource table (scope active) or the scope table (no scope), reusing
	// the app's existing activation paths.
	TypeCatalog() []TypeRow
	SelectType(typeName string) tea.Cmd
}

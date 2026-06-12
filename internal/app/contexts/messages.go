package contexts

import (
	"time"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// ErrMsg surfaces a command failure in the app's error modal; routed at the
// same top-level position the app's generic error message uses.
type ErrMsg struct {
	Err error
}

func (e ErrMsg) Error() string { return e.Err.Error() }

// DeviceAuthStartedMsg is emitted once RegisterClient + StartDeviceAuthorization
// succeed, carrying everything the poll loop needs.
type DeviceAuthStartedMsg struct {
	ClientID                string
	ClientSecret            string
	DeviceCode              string
	VerificationURIComplete string
	Interval                int32
	ExpiresIn               int32
	RegistrationExpires     time.Time
}

// SSORegistrationRegisteredMsg is emitted after RegisterClient succeeds without
// starting a device authorization flow.
type SSORegistrationRegisteredMsg struct {
	ClientID            string
	ClientSecret        string
	RegistrationExpires time.Time
}

// AuthPollMsg re-arms the device-auth poll: authorization is still pending.
type AuthPollMsg struct{}

// AuthCompleteMsg carries the token material from a successful CreateToken.
type AuthCompleteMsg struct {
	AccessToken  string
	RefreshToken string
	TokenExpires time.Time
}

// AuthTimeoutMsg signals the device code expired before the user authorized.
type AuthTimeoutMsg struct{}

type SSOAccountRolesLoadedMsg struct {
	SSORegistrationID config.CredentialID
	Fingerprint       string
	Items             []AccountRoleItem
	Creds             config.SSOCreds
	Cached            bool
}

type SSOAccountRolesStreamMsg struct {
	Event  SSOAccountRolesStreamEvent
	Events <-chan SSOAccountRolesStreamEvent
}

type SSOAccountRolesStreamEvent struct {
	SSORegistrationID  config.CredentialID
	Fingerprint        string
	Items              []AccountRoleItem
	Creds              config.SSOCreds
	AccountsDiscovered int
	AccountsCompleted  int
	Err                error
	Done               bool
}

type SSOAccountRolesLoadErrMsg struct {
	SSORegistrationID config.CredentialID
	Fingerprint       string
	Err               error
}

// SDKProfilesLoadedMsg carries the discovered shared-config profiles for the
// SDK profile picker. Gen is the picker's stale-guard discriminator; there is
// no error counterpart because discovery never hard-fails (missing files mean
// zero profiles, and the picker's empty state points at manual entry).
type SDKProfilesLoadedMsg struct {
	Gen   int
	Items []SDKProfileItem
}

type CredentialRegionsLoadedMsg struct {
	CredentialContextID config.CredentialID
	Fingerprint         string
	Items               []RegionItem
	Cached              bool
}

type CredentialRegionsLoadErrMsg struct {
	CredentialContextID config.CredentialID
	Fingerprint         string
	Err                 error
}

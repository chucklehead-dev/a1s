package config

// This file owns the sensitive credential value types and their validity
// semantics. Persistence lives in credstore.go; encryption in credcrypto.go.

import "time"

// Creds holds sensitive material persisted to credentials.yaml (mode 0600).
// This is the future keychain/encryption boundary: swapping CredStore for a
// keychain-backed implementation should touch nothing outside this package.
type Creds struct {
	SSORegistrations map[CredentialID]SSOCreds `yaml:"ssoRegistrations,omitempty"`
}

func (c Creds) IsZero() bool {
	return len(c.SSORegistrations) == 0
}

type SSOCreds struct {
	ClientID            string    `yaml:"clientId"`
	ClientSecret        string    `yaml:"clientSecret"`
	RegistrationExpires time.Time `yaml:"registrationExpires"`
	AccessToken         string    `yaml:"accessToken"`
	RefreshToken        string    `yaml:"refreshToken"`
	TokenExpires        time.Time `yaml:"tokenExpires"`
}

func (c SSOCreds) IsZero() bool {
	return c.ClientID == "" &&
		c.ClientSecret == "" &&
		c.RegistrationExpires.IsZero() &&
		c.AccessToken == "" &&
		c.RefreshToken == "" &&
		c.TokenExpires.IsZero()
}

// TokenSkew is the safety margin treated as "already expired": a token within
// this window of its expiry is refreshed early, so we never race the server
// clock and present a token that expires mid-request.
const TokenSkew = time.Minute

// TokenValidFor reports whether the SSO token for id is present and unexpired.
func (c Creds) TokenValidFor(id CredentialID) bool {
	sso, ok := c.SSORegistrations[id]
	return ok && sso.TokenValid()
}

// TokenValid reports whether this SSO credential set is present and unexpired.
func (c SSOCreds) TokenValid() bool {
	return c.tokenValidAt(time.Now())
}

func (c SSOCreds) tokenValidAt(now time.Time) bool {
	return c.AccessToken != "" &&
		c.RefreshToken != "" &&
		!c.TokenExpires.IsZero() &&
		now.Add(TokenSkew).Before(c.TokenExpires)
}

// ClientRegistrationValidFor reports whether id has a usable OIDC client
// registration.
func (c Creds) ClientRegistrationValidFor(id CredentialID) bool {
	sso, ok := c.SSORegistrations[id]
	return ok && sso.ClientRegistrationValid()
}

// ClientRegistrationValid reports whether this SSO credential set has a usable
// OIDC client registration.
func (c SSOCreds) ClientRegistrationValid() bool {
	return c.registrationValidAt(time.Now())
}

func (c SSOCreds) registrationValidAt(now time.Time) bool {
	return c.ClientID != "" &&
		c.ClientSecret != "" &&
		!c.RegistrationExpires.IsZero() &&
		now.Before(c.RegistrationExpires)
}

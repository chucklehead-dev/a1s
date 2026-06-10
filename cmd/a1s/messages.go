package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"time"

	"charm.land/bubbles/v2/list"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// errMsg surfaces a non-fatal error in the status bar.
type errMsg struct {
	err error
}

func (e errMsg) Error() string { return e.err.Error() }

// deviceAuthStartedMsg is emitted once RegisterClient + StartDeviceAuthorization
// succeed, carrying everything the poll loop needs.
type deviceAuthStartedMsg struct {
	clientID                string
	clientSecret            string
	deviceCode              string
	verificationURIComplete string
	interval                int32
	expiresIn               int32
	registrationExpires     time.Time
}

// ssoRegistrationRegisteredMsg is emitted after RegisterClient succeeds without
// starting a device authorization flow.
type ssoRegistrationRegisteredMsg struct {
	clientID            string
	clientSecret        string
	registrationExpires time.Time
}

// authPollMsg re-arms the device-auth poll: authorization is still pending.
type authPollMsg struct{}

// authCompleteMsg carries the token material from a successful CreateToken.
type authCompleteMsg struct {
	accessToken  string
	refreshToken string
	tokenExpires time.Time
}

// authTimeoutMsg signals the device code expired before the user authorized.
type authTimeoutMsg struct{}

type ssoAccountRolesLoadedMsg struct {
	ssoRegistrationID config.CredentialID
	fingerprint       string
	items             []accountRoleItem
	creds             config.SSOCreds
	cached            bool
}

type ssoAccountRolesStreamMsg struct {
	event  ssoAccountRolesStreamEvent
	events <-chan ssoAccountRolesStreamEvent
}

type ssoAccountRolesStreamEvent struct {
	ssoRegistrationID  config.CredentialID
	fingerprint        string
	items              []accountRoleItem
	creds              config.SSOCreds
	accountsDiscovered int
	accountsCompleted  int
	err                error
	done               bool
}

type ssoAccountRolesLoadErrMsg struct {
	ssoRegistrationID config.CredentialID
	fingerprint       string
	err               error
}

type credentialRegionsLoadedMsg struct {
	credentialContextID config.CredentialID
	fingerprint         string
	items               []regionItem
	cached              bool
}

type credentialRegionsLoadErrMsg struct {
	credentialContextID config.CredentialID
	fingerprint         string
	err                 error
}

// resourceTypesLoadedMsg delivers resource-type list items for a scope. scopeKey
// is the current browse-scope cache key and is used to populate the session type
// cache.
type resourceTypesLoadedMsg struct {
	scopeKey string
	items    []list.Item
}

// ---- resource creation & update ---------------------------------------------

// The write-path messages live in internal/app/mutate; these aliases keep the
// package-local names while the cluster migrates.
type mutationOp = mutate.MutationOp

const (
	mutationCreate = mutate.MutationCreate
	mutationUpdate = mutate.MutationUpdate
)

type createSchemaLoadedMsg = mutate.CreateSchemaLoadedMsg

type editReadyMsg = mutate.EditReadyMsg

type editorClosedMsg = mutate.EditorClosedMsg

type mutationStartedMsg = mutate.MutationStartedMsg

type mutationStartErrMsg = mutate.MutationStartErrMsg

type mutationDoneMsg = mutate.MutationDoneMsg

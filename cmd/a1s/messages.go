package main

import (
	"time"

	"charm.land/bubbles/v2/list"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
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

// The browse cluster's async messages live in internal/app/browse; these
// aliases keep the package-local names while the cluster migrates.
type resourcesPageMsg = browse.PageMsg

type resourcesPageErrMsg = browse.PageErrMsg

type resourceDetailReadyMsg = browse.DetailReadyMsg

type resourceFilterDebouncedMsg = browse.FilterDebouncedMsg

type schemaLoadedMsg = browse.SchemaColumnsMsg

// resourceTypesLoadedMsg delivers resource-type list items for a scope. scopeKey
// is the current browse-scope cache key and is used to populate the session type
// cache.
type resourceTypesLoadedMsg struct {
	scopeKey string
	items    []list.Item
}

// ---- resource creation & update ---------------------------------------------

// mutationOp discriminates the write operations in the shared create/update
// async flow, driving status text and post-success behaviour. (Deletes do not
// flow through here: they run on the delete-batch machinery in
// model_delete_batch.go.)
type mutationOp int

const (
	mutationCreate mutationOp = iota
	mutationUpdate
)

func (o mutationOp) verb() string {
	if o == mutationUpdate {
		return "update"
	}
	return "create"
}

// createSchemaLoadedMsg delivers a resource type's description (schema +
// provisioning type) so the create flow can build a YAML skeleton, validate the
// document, and gate NON_PROVISIONABLE types. Like schemaLoadedMsg it carries no
// gen — the description is a pure function of (scope, type) — and self-identifies
// by scopeKey + typeName for stale-guarding. schema/provisioning are empty when
// the type's description was unavailable (create still proceeds with a free-form
// skeleton and syntax-only validation, and no provisioning gate). It is also the
// silent list-entry pre-warm message: with no create pending its handler just
// populates the in-session + persistent caches.
type createSchemaLoadedMsg struct {
	scopeKey     string
	typeName     string
	schema       string
	provisioning string
}

// editReadyMsg delivers everything the edit flow needs to open $EDITOR: the
// resource's FRESH current-state JSON (the patch baseline + diff "before") plus
// the type's schema and provisioning type. It self-identifies by scopeKey +
// typeName + identifier, matched against the live editSess to drop a stale load.
// err is set when the current-state GetResource failed (the edit is abandoned);
// an empty schema/provisioning just means no validation/IMMUTABLE warning.
type editReadyMsg struct {
	scopeKey     string
	typeName     string
	identifier   string
	current      string
	schema       string
	provisioning string
	err          error
}

// editorClosedMsg is delivered when the external $EDITOR launched for a create
// exits (via tea.ExecProcess). path is the temp file that was edited; err is any
// launch/run failure. The handler re-reads path, validates, and either reopens
// the editor (errors annotated in-file) or opens the submit confirmation. It is
// matched against the live createSess (path) to drop a stale close.
type editorClosedMsg struct {
	path string
	err  error
}

// mutationStartedMsg reports that the initial CreateResource/UpdateResource call
// succeeded and returned a RequestToken. gen + scopeKey + typeName attribute it
// to the browse generation/scope at submit time so a navigation-away drops it.
// token is empty only if the service returned no progress token (then the handler
// treats the mutation as already done). sourcePath is the create/edit temp file,
// kept so an async failure can reopen the right document.
type mutationStartedMsg struct {
	op         mutationOp
	gen        int
	scopeKey   string
	typeName   string
	identifier string
	token      string
	sourcePath string
}

// mutationStartErrMsg reports a SYNCHRONOUS failure of the CreateResource/
// UpdateResource call itself (bad payload, AccessDenied, …). When the session is
// still current the document reopens with the error annotated; otherwise the
// shared error modal surfaces it.
type mutationStartErrMsg struct {
	op         mutationOp
	gen        int
	scopeKey   string
	typeName   string
	err        error
	sourcePath string
}

// mutationDoneMsg reports the terminal outcome of the ResourceRequestSuccessWaiter
// poll: err == nil on SUCCESS, non-nil on FAILED or waiter timeout. Same
// discriminators as mutationStartedMsg; dropped if the browse generation/scope
// changed while the waiter was blocking. sourcePath carries the create temp file
// through so the handler can reopen it on failure (and clean it up otherwise).
type mutationDoneMsg struct {
	op         mutationOp
	gen        int
	scopeKey   string
	typeName   string
	identifier string
	err        error
	sourcePath string
}

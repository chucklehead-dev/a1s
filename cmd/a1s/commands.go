package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	rtdebug "runtime/debug"
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// ---- list item types -------------------------------------------------------

// accountRoleItem is a selectable account+role pair.
type accountRoleItem struct {
	accountID   string
	accountName string
	roleName    string
}

func (i accountRoleItem) Title() string {
	account := firstNonEmpty(i.accountName, i.accountID)
	if account == "" {
		return i.roleName
	}
	return fmt.Sprintf("%s @ %s", i.roleName, account)
}
func (i accountRoleItem) Description() string { return i.accountID }
func (i accountRoleItem) FilterValue() string {
	return i.roleName + " " + i.accountName + " " + i.accountID
}

type regionItem struct {
	name      string
	optStatus string
}

func (i regionItem) Title() string       { return i.name }
func (i regionItem) Description() string { return i.optStatus }
func (i regionItem) FilterValue() string { return i.name + " " + i.optStatus }

// resourceTypeItem is a selectable CloudFormation resource type name.
type resourceTypeItem struct {
	typeName string
	aliases  []string
}

func (i resourceTypeItem) Title() string       { return i.typeName }
func (i resourceTypeItem) Description() string { return strings.Join(i.aliases, ", ") }
func (i resourceTypeItem) FilterValue() string {
	if len(i.aliases) == 0 {
		return i.typeName
	}
	return i.typeName + " " + strings.Join(i.aliases, " ")
}

// ---- device auth -----------------------------------------------------------

// registerSSOClientCmd registers an OIDC client for a registration credential.
func registerSSOClientCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		reg, err := c.oidc.RegisterClient(ctx, &ssooidc.RegisterClientInput{
			ClientName: aws.String("a1s"),
			ClientType: aws.String("public"),
			GrantTypes: []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"},
			Scopes:     []string{"sso:account:access"},
		})
		if err != nil {
			return errMsg{err: fmt.Errorf("register client: %w", err)}
		}
		return ssoRegistrationRegisteredMsg{
			clientID:            aws.ToString(reg.ClientId),
			clientSecret:        aws.ToString(reg.ClientSecret),
			registrationExpires: time.Unix(reg.ClientSecretExpiresAt, 0),
		}
	}
}

// startDeviceAuthorizationCmd starts device authorization using an existing
// OIDC client registration and returns the verification URL + poll parameters.
func startDeviceAuthorizationCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		// Snapshot once: this runs on a command goroutine while the Update
		// goroutine may install fresh registration material.
		reg := c.credsSnapshot()
		if reg.ClientID == "" || reg.ClientSecret == "" {
			return errMsg{err: fmt.Errorf("SSO registration is not registered")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		dev, err := c.oidc.StartDeviceAuthorization(ctx, &ssooidc.StartDeviceAuthorizationInput{
			ClientId:     aws.String(reg.ClientID),
			ClientSecret: aws.String(reg.ClientSecret),
			StartUrl:     aws.String(c.startURL),
		})
		if err != nil {
			return errMsg{err: fmt.Errorf("start device authorization: %w", err)}
		}

		return deviceAuthStartedMsg{
			clientID:                reg.ClientID,
			clientSecret:            reg.ClientSecret,
			deviceCode:              aws.ToString(dev.DeviceCode),
			verificationURIComplete: aws.ToString(dev.VerificationUriComplete),
			interval:                dev.Interval,
			expiresIn:               dev.ExpiresIn,
			registrationExpires:     reg.RegistrationExpires,
		}
	}
}

// registerAndStartDeviceAuthCmd registers an OIDC client and starts a device
// authorization, returning the verification URL + poll parameters.
func registerAndStartDeviceAuthCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		msg := registerSSOClientCmd(c)()
		reg, ok := msg.(ssoRegistrationRegisteredMsg)
		if !ok {
			return msg
		}
		c.setRegistration(reg.clientID, reg.clientSecret, reg.registrationExpires)
		return startDeviceAuthorizationCmd(c)()
	}
}

func authorizeSSOClientCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		if creds := c.credsSnapshot(); creds.AccessToken != "" || creds.RefreshToken != "" {
			ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
			defer cancel()
			token, err := c.RetrieveToken(ctx)
			if err == nil {
				// Re-snapshot: RetrieveToken may have rotated the refresh
				// token, and the completion message must carry the pair that
				// matches the returned access token.
				refreshed := c.credsSnapshot()
				return authCompleteMsg{
					accessToken:  token,
					refreshToken: refreshed.RefreshToken,
					tokenExpires: refreshed.TokenExpires,
				}
			}
		}
		return startDeviceAuthorizationCmd(c)()
	}
}

// deviceAuthParams carries the immutable poll state for pollTokenCmd.
type deviceAuthParams struct {
	region       string
	clientID     string
	clientSecret string
	deviceCode   string
	interval     time.Duration
	deadline     time.Time
}

// pollTokenOnce performs one device-code CreateToken attempt and maps the
// outcome to a typed message: authTimeoutMsg once past the deadline or on
// ExpiredToken, authPollMsg while authorization is pending or the server asks us
// to slow down (re-arm), authCompleteMsg with the token material on success, and
// errMsg otherwise. It is split out of pollTokenCmd's tea.Tick wrapper, and takes
// the ssooidcAPI seam rather than building a client inline, so the deadline +
// error-class mapping is unit-testable without a tick or a live OIDC endpoint.
func pollTokenOnce(p deviceAuthParams, oidc ssooidcAPI) tea.Msg {
	if time.Now().After(p.deadline) {
		return authTimeoutMsg{}
	}
	ctx := context.Background()
	out, err := oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     &p.clientID,
		ClientSecret: &p.clientSecret,
		DeviceCode:   &p.deviceCode,
		GrantType:    aws.String("urn:ietf:params:oauth:grant-type:device_code"),
	})
	if err != nil {
		if _, ok := errors.AsType[*ssooidctypes.AuthorizationPendingException](err); ok {
			return authPollMsg{}
		}
		if _, ok := errors.AsType[*ssooidctypes.SlowDownException](err); ok {
			return authPollMsg{}
		}
		if _, ok := errors.AsType[*ssooidctypes.ExpiredTokenException](err); ok {
			return authTimeoutMsg{}
		}
		return errMsg{err: fmt.Errorf("create token: %w", err)}
	}
	return authCompleteMsg{
		accessToken:  aws.ToString(out.AccessToken),
		refreshToken: aws.ToString(out.RefreshToken),
		tokenExpires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}
}

// pollTokenCmd waits `interval`, then performs one pollTokenOnce attempt on the
// given OIDC seam (the SSO client's own oidc in production). It re-arms itself via
// authPollMsg while authorization is pending. The poll is deliberately absent
// from the stale-guard matrix: only the active device-auth owner re-arms
// authPollMsg, so navigating away strands the chain rather than mis-delivering a
// stale result.
func pollTokenCmd(p deviceAuthParams, oidc ssooidcAPI) tea.Cmd {
	return tea.Tick(p.interval, func(_ time.Time) tea.Msg {
		return pollTokenOnce(p, oidc)
	})
}

// ---- scope loaders ---------------------------------------------------------

// awsCallTimeout bounds every scope-loader AWS call. Without it a hung
// ListResources (or any paginated read) would block the issuing tea.Cmd
// goroutine forever; the deadline turns that into a surfaced errMsg. Device
// auth has its own poll deadline and is intentionally excluded.
const awsCallTimeout = 30 * time.Second

// mutationWaitTimeout bounds the ResourceRequestSuccessWaiter poll. Unlike
// awsCallTimeout (a single round-trip), a create/delete provisions server-side
// and can take minutes, so the completion waiter gets its own, generous deadline.
// The user can navigate away meanwhile; the late mutationDoneMsg is gen-dropped.
const mutationWaitTimeout = 5 * time.Minute

func loadSsoAccountRolesCmd(id config.CredentialID, fingerprint string, c *ssoClient, lister accountLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, err := c.RetrieveToken(ctx)
		if err != nil {
			return ssoAccountRolesLoadErrMsg{ssoRegistrationID: id, fingerprint: fingerprint, err: err}
		}
		roles, err := lister.ListAccountsAndRoles(ctx, token)
		if err != nil {
			return ssoAccountRolesLoadErrMsg{ssoRegistrationID: id, fingerprint: fingerprint, err: err}
		}
		items := accountRoleItems(roles)
		if cache != nil {
			_ = cache.PutAccountRoles(string(id), fingerprint, accountRolesFromItems(items))
		}
		return ssoAccountRolesLoadedMsg{ssoRegistrationID: id, fingerprint: fingerprint, items: items, creds: c.credsSnapshot()}
	}
}

type streamingAccountLister interface {
	ListAccountsAndRolesStream(ctx context.Context, token string, emit func(awsclient.AccountRoleUpdate) bool) ([]awsclient.AccountRole, error)
}

func streamSsoAccountRolesCmd(id config.CredentialID, fingerprint string, c *ssoClient, lister accountLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		events := make(chan ssoAccountRolesStreamEvent, 16)
		go runSsoAccountRolesStream(id, fingerprint, c, lister, cache, events)
		return waitForSsoAccountRolesStream(events)()
	}
}

func waitForSsoAccountRolesStream(events <-chan ssoAccountRolesStreamEvent) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-events
		if !ok {
			return ssoAccountRolesStreamMsg{events: events, event: ssoAccountRolesStreamEvent{done: true}}
		}
		return ssoAccountRolesStreamMsg{events: events, event: event}
	}
}

func runSsoAccountRolesStream(id config.CredentialID, fingerprint string, c *ssoClient, lister accountLister, cache *scopecache.Cache, events chan<- ssoAccountRolesStreamEvent) {
	defer close(events)
	ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
	defer cancel()
	send := func(event ssoAccountRolesStreamEvent) bool {
		select {
		case events <- event:
			return true
		case <-ctx.Done():
			return false
		}
	}
	// This is a raw goroutine outside both Bubble Tea and the fetch pool, so it
	// carries its own recovery (the architecture guide's goroutine invariant):
	// convert a panic into a normal stream error event so the modal surfaces it,
	// instead of crashing the whole TUI in alt-screen. Registered after the
	// close(events) defer so it still runs before the channel closes.
	defer func() {
		if v := recover(); v != nil {
			log.Printf("a1s: sso account-role stream panic id=%s: %v\n%s", id, v, rtdebug.Stack())
			send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, err: fmt.Errorf("sso account/role listing panicked: %v", v)})
		}
	}()
	token, err := c.RetrieveToken(ctx)
	if err != nil {
		send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, err: err})
		return
	}
	var roles []awsclient.AccountRole
	if streamer, ok := lister.(streamingAccountLister); ok {
		roles, err = streamer.ListAccountsAndRolesStream(ctx, token, func(update awsclient.AccountRoleUpdate) bool {
			items := accountRoleItems(update.Items)
			if len(items) == 0 && update.AccountsDiscovered == 0 && update.AccountsCompleted == 0 {
				return true
			}
			return send(ssoAccountRolesStreamEvent{
				ssoRegistrationID:  id,
				fingerprint:        fingerprint,
				items:              items,
				accountsDiscovered: update.AccountsDiscovered,
				accountsCompleted:  update.AccountsCompleted,
			})
		})
	} else {
		roles, err = lister.ListAccountsAndRoles(ctx, token)
		if err == nil {
			items := accountRoleItems(roles)
			if len(items) > 0 {
				send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, items: items})
			}
		}
	}
	if err != nil {
		send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, err: err})
		return
	}
	items := accountRoleItems(roles)
	if cache != nil {
		_ = cache.PutAccountRoles(string(id), fingerprint, accountRolesFromItems(items))
	}
	send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, creds: c.credsSnapshot(), done: true})
}

func loadCredentialRegionsCmd(id config.CredentialID, fingerprint string, resolver credentialResolver, listerFor func(credentialResolution) regionLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		if resolver == nil {
			return credentialRegionsLoadErrMsg{credentialContextID: id, fingerprint: fingerprint, err: fmt.Errorf("credential resolver is not configured")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		resolved, err := resolver.ResolveCredential(ctx, id)
		if err != nil {
			return credentialRegionsLoadErrMsg{credentialContextID: id, fingerprint: fingerprint, err: err}
		}
		if resolved.Provider == nil {
			return credentialRegionsLoadErrMsg{credentialContextID: id, fingerprint: fingerprint, err: fmt.Errorf("credential %q resolved no provider", id)}
		}
		if listerFor == nil {
			return credentialRegionsLoadErrMsg{credentialContextID: id, fingerprint: fingerprint, err: fmt.Errorf("region lister is not configured")}
		}
		lister := listerFor(resolved)
		if lister == nil {
			return credentialRegionsLoadErrMsg{credentialContextID: id, fingerprint: fingerprint, err: fmt.Errorf("region lister is not configured")}
		}
		regions, err := lister.ListRegions(ctx)
		if err != nil {
			return credentialRegionsLoadErrMsg{credentialContextID: id, fingerprint: fingerprint, err: err}
		}
		items := regionItems(regions)
		_ = cache.PutCredentialRegions(string(id), fingerprint, regionsFromItems(items))
		return credentialRegionsLoadedMsg{credentialContextID: id, fingerprint: fingerprint, items: items}
	}
}

// loadResourceTypesCmd lists public, live CloudFormation resource types for the
// current scope, served from the persistent global scope cache when fresh, else
// fetched (~2000 names, paginated) and cached. scopeKey attributes the result to
// the browse scope it was requested for, populating the session type cache.
func loadResourceTypesCmd(lister typeLister, cache *scopecache.Cache, accountID, region, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		if names, ok := cache.GetGlobalTypes(); ok {
			return resourceTypesLoadedMsg{scopeKey: scopeKey, items: typeItemsFromNames(names)}
		}
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		types, err := lister.ListResourceTypes(ctx)
		if err != nil {
			return errMsg{err: err}
		}
		items := resourceTypeItems(types)
		_ = accountID
		_ = region
		_ = cache.PutGlobalTypes(typeItemNames(items))
		return resourceTypesLoadedMsg{scopeKey: scopeKey, items: items}
	}
}

func typeItemNames(items []list.Item) []string {
	names := make([]string, 0, len(items))
	for _, it := range items {
		if t, ok := it.(resourceTypeItem); ok {
			names = append(names, t.typeName)
		}
	}
	return names
}

func typeItemsFromNames(names []string) []list.Item {
	items := make([]list.Item, 0, len(names))
	for _, n := range names {
		items = append(items, resourceTypeItem{typeName: n})
	}
	return items
}

// ---- resource list & detail ------------------------------------------------

// loadResourcesForScopeCmd fetches a single page for a single-scope browse.
func loadResourcesForScopeCmd(lister resourceLister, gen int, typeName string, scope browseScope, nextToken *string, pageSize int) tea.Cmd {
	return loadResourcesForTargetScopeCmd(lister, gen, typeName, scope, scope, nextToken, pageSize)
}

// loadResourcesForTargetScopeCmd fetches a single page of ListResources for the
// current type, continuing from nextToken. pageSize sets MaxResults so pages map
// to the UI's prefetch/fan-out unit. gen + typeName + targetScope attribute the
// page to the active browse target, while rowScope identifies the RegionScope
// that owns every returned row.
func loadResourcesForTargetScopeCmd(lister resourceLister, gen int, typeName string, targetScope, rowScope browseScope, nextToken *string, pageSize int) tea.Cmd {
	if pageSize <= 0 {
		pageSize = 25
	}
	scopeKey := rowScope.cacheKey()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		page, err := lister.ListResources(ctx, typeName, nextToken, pageSize)
		if err != nil {
			return resourcesPageErrMsg{gen: gen, typeName: typeName, targetScope: targetScope, scope: rowScope, scopeKey: scopeKey, err: err}
		}
		return resourcesPageMsg{
			gen:         gen,
			ids:         page.IDs,
			props:       page.Props,
			nextToken:   page.NextToken,
			typeName:    typeName,
			targetScope: targetScope,
			scope:       rowScope,
			scopeKey:    scopeKey,
		}
	}
}

func loadResourceDetailForRefCmd(getter fetch.DetailGetter, gen int, typeName string, ref resourceRef) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		raw, err := getter.GetDetail(ctx, typeName, ref.identifier)
		return resourceDetailReadyMsg{
			gen:        gen,
			typeName:   typeName,
			scope:      ref.scope,
			scopeKey:   ref.scope.cacheKey(),
			identifier: ref.identifier,
			json:       raw,
			err:        err,
		}
	}
}

// fetchTypeInfo resolves a type's description (schema + provisioning type) through
// the persistent type cache: a fresh cache hit is returned without any network
// call; on a miss it calls DescribeType (via the describer) and writes the result
// back to the cache (best-effort — a cache write failure never fails the fetch).
// The cache is global (keyed by type name), so this is region-agnostic. A nil
// cache degrades to a plain describer call.
func fetchTypeInfo(ctx context.Context, cache *typecache.Cache, describer schemaDescriber, typeName string) (typecache.Description, error) {
	if d, ok := cache.Get(typeName); ok {
		return d, nil
	}
	d, err := describer.DescribeType(ctx, typeName)
	if err != nil {
		return typecache.Description{}, err
	}
	_ = cache.Put(d)
	return d, nil
}

// loadResourceSchemaCmd fetches the CloudFormation schema for a resource type
// (through the persistent type cache) and parses its top-level property names into
// selectable column candidates. A failure or an empty/unparseable schema yields
// columns=nil, signalling the caller to fall back to property names observed in
// already-fetched resource details.
func loadResourceSchemaCmd(describer schemaDescriber, cache *typecache.Cache, typeName, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		desc, err := fetchTypeInfo(ctx, cache, describer, typeName)
		if err != nil {
			// Treated as non-fatal: surface as a fallback signal, not an error.
			return schemaLoadedMsg{typeName: typeName, scopeKey: scopeKey, columns: nil}
		}
		return schemaLoadedMsg{typeName: typeName, scopeKey: scopeKey, columns: props.ParseSchemaProperties(desc.Schema)}
	}
}

// ---- resource creation & deletion ------------------------------------------

// createResourceCmd issues CreateResource for an already-validated desired-state
// JSON and, on success, returns mutationStartedMsg to arm the completion waiter.
// gen/scopeKey/typeName attribute the result for stale-guarding. A synchronous
// failure is the discriminated mutationStartErrMsg (so the create form can stay
// editable) rather than the generic errMsg.
func createResourceCmd(mut resourceMutator, gen int, typeName, scopeKey, desiredState, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, id, err := mut.CreateResource(ctx, typeName, desiredState)
		if err != nil {
			return mutationStartErrMsg{op: mutationCreate, gen: gen, scopeKey: scopeKey, typeName: typeName, err: err, sourcePath: sourcePath}
		}
		return mutationStartedMsg{op: mutationCreate, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: id, token: token, sourcePath: sourcePath}
	}
}

// deleteResourceCmd issues DeleteResource for identifier and, on success, returns
// mutationStartedMsg to arm the completion waiter. Mirrors createResourceCmd.
func deleteResourceCmd(mut resourceMutator, gen int, typeName, scopeKey, identifier string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, err := mut.DeleteResource(ctx, typeName, identifier)
		if err != nil {
			return mutationStartErrMsg{op: mutationDelete, gen: gen, scopeKey: scopeKey, typeName: typeName, err: err}
		}
		return mutationStartedMsg{op: mutationDelete, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: identifier, token: token}
	}
}

// updateResourceCmd issues UpdateResource with an already-computed RFC-6902 patch
// document and, on success, returns mutationStartedMsg to arm the completion
// waiter. Mirrors createResourceCmd: gen/scopeKey/typeName attribute the result,
// sourcePath carries the edit temp file so an async failure can reopen the same
// document, and a synchronous failure is the discriminated mutationStartErrMsg.
func updateResourceCmd(mut resourceMutator, gen int, typeName, scopeKey, identifier, patchDocument, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, err := mut.UpdateResource(ctx, typeName, identifier, patchDocument)
		if err != nil {
			return mutationStartErrMsg{op: mutationUpdate, gen: gen, scopeKey: scopeKey, typeName: typeName, err: err, sourcePath: sourcePath}
		}
		return mutationStartedMsg{op: mutationUpdate, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: identifier, token: token, sourcePath: sourcePath}
	}
}

// newIdempotencyToken returns a random hex token for a CloudControl ClientToken
// (idempotency key). 16 random bytes → 32 hex chars, well within the 128-char
// limit; crypto/rand failure (effectively never) falls back to a fixed token,
// which still keeps a single submit's SDK retries idempotent.
func newIdempotencyToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "a1s-update-token"
	}
	return hex.EncodeToString(b[:])
}

// awaitMutationCmd blocks on the ResourceRequestSuccessWaiter until the request
// reaches a terminal state or mutationWaitTimeout elapses, then reports
// mutationDoneMsg (err nil on SUCCESS). It blocks in its own tea.Cmd goroutine,
// which bubbletea v2 panic-recovers — no manual recover needed.
func awaitMutationCmd(w mutationWaiter, op mutationOp, gen int, typeName, scopeKey, identifier, token, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), mutationWaitTimeout)
		defer cancel()
		err := w.Wait(ctx, token, mutationWaitTimeout)
		return mutationDoneMsg{op: op, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: identifier, err: err, sourcePath: sourcePath}
	}
}

// loadCreateSchemaCmd fetches a type's description (through the persistent type
// cache) so the create flow can build a skeleton, run full validation, and gate
// NON_PROVISIONABLE types. scopeKey + typeName self-identify it (no gen — the
// description is a pure function of scope/type). An unavailable description yields
// an empty schema + empty provisioning (create proceeds free-form, no gate). It is
// also reused as the silent list-entry pre-warm: with no create pending, the
// handler just caches the result.
func loadCreateSchemaCmd(describer schemaDescriber, cache *typecache.Cache, typeName, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		desc, err := fetchTypeInfo(ctx, cache, describer, typeName)
		if err != nil {
			// non-fatal: free-form skeleton + syntax-only validation, no gate.
			return createSchemaLoadedMsg{scopeKey: scopeKey, typeName: typeName}
		}
		return createSchemaLoadedMsg{scopeKey: scopeKey, typeName: typeName, schema: desc.Schema, provisioning: desc.ProvisioningType}
	}
}

// loadEditCmd gathers everything the edit flow needs to open $EDITOR: the resource
// type's description (schema + provisioning, via the persistent cache) AND the
// FRESH current state of the resource (a one-shot GetResource through the priority
// detail getter, so the patch baseline and the diff "before" reflect live state,
// not a possibly-stale cached detail). The current-state fetch is the load-bearing
// one (it errors the edit); a type-info failure is non-fatal (empty schema, no
// IMMUTABLE warning). scopeKey + typeName + identifier identify the live edit
// session for stale-guarding.
func loadEditCmd(getter fetch.DetailGetter, describer schemaDescriber, cache *typecache.Cache, typeName, identifier, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		desc, _ := fetchTypeInfo(ctx, cache, describer, typeName)
		current, err := getter.GetDetail(ctx, typeName, identifier)
		if err != nil {
			return editReadyMsg{scopeKey: scopeKey, typeName: typeName, identifier: identifier, err: err}
		}
		return editReadyMsg{
			scopeKey:     scopeKey,
			typeName:     typeName,
			identifier:   identifier,
			current:      current,
			schema:       desc.Schema,
			provisioning: desc.ProvisioningType,
		}
	}
}

// editResourceCmd suspends the TUI and opens path in $EDITOR via tea.ExecProcess
// (the k9s-style edit flow), returning editorClosedMsg when the editor exits.
func editResourceCmd(path string) tea.Cmd {
	return tea.ExecProcess(editorCommand(path), func(err error) tea.Msg {
		return editorClosedMsg{path: path, err: err}
	})
}

// The pure JSON/YAML property helpers (parseProps, parsePropsKeys, lookupKey,
// scalarString, topLevelKeys, propertiesToYAML, parseSchemaProperties) now live
// in internal/props.

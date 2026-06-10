package main

import (
	"context"
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// These tests exercise the scope loaders through the loader seam (loaders_iface.go)
// with fakes, mirroring fetch_test.go's fakeGetter approach. They run each
// tea.Cmd closure directly (msg := cmd()) — no event loop — consistent with the
// pure-state testing rule.

// --- fakes -----------------------------------------------------------------

type fakeAccountLister struct {
	gotToken string
	items    []list.Item
	err      error
}

func (f *fakeAccountLister) ListAccountsAndRoles(ctx context.Context, token string) ([]awsclient.AccountRole, error) {
	f.gotToken = token
	roles := make([]awsclient.AccountRole, 0, len(f.items))
	for _, item := range f.items {
		if it, ok := item.(accountRoleItem); ok {
			roles = append(roles, awsclient.AccountRole{AccountID: it.accountID, AccountName: it.accountName, RoleName: it.roleName})
		}
	}
	return roles, f.err
}

type fakeStreamingAccountLister struct {
	gotToken string
	batches  [][]awsclient.AccountRole
	err      error
}

func (f *fakeStreamingAccountLister) ListAccountsAndRoles(ctx context.Context, token string) ([]awsclient.AccountRole, error) {
	f.gotToken = token
	roles := make([]awsclient.AccountRole, 0)
	for _, batch := range f.batches {
		roles = append(roles, batch...)
	}
	return roles, f.err
}

func (f *fakeStreamingAccountLister) ListAccountsAndRolesStream(ctx context.Context, token string, emit func(awsclient.AccountRoleUpdate) bool) ([]awsclient.AccountRole, error) {
	f.gotToken = token
	roles := make([]awsclient.AccountRole, 0)
	for _, batch := range f.batches {
		roles = append(roles, batch...)
		if emit != nil && !emit(awsclient.AccountRoleUpdate{Items: batch, AccountsDiscovered: 1, AccountsCompleted: 1}) {
			return roles, ctx.Err()
		}
	}
	return roles, f.err
}

type fakeTypeLister struct {
	items []list.Item
	err   error
}

func (f *fakeTypeLister) ListResourceTypes(ctx context.Context) ([]awsclient.ResourceType, error) {
	types := make([]awsclient.ResourceType, 0, len(f.items))
	for _, item := range f.items {
		if it, ok := item.(resourceTypeItem); ok {
			types = append(types, awsclient.ResourceType{TypeName: it.typeName})
		}
	}
	return types, f.err
}

type fakeRegionLister struct {
	items []regionItem
	err   error
}

func (f *fakeRegionLister) ListRegions(ctx context.Context) ([]awsclient.Region, error) {
	regions := make([]awsclient.Region, 0, len(f.items))
	for _, item := range f.items {
		regions = append(regions, awsclient.Region{Name: item.name, OptStatus: item.optStatus})
	}
	return regions, f.err
}

type fakeResourceLister struct {
	gotType     string
	gotNext     *string
	gotPageSize int
	ids         []string
	props       []string
	next        *string
	err         error
}

func (f *fakeResourceLister) ListResources(ctx context.Context, typeName string, nextToken *string, pageSize int) (awsclient.ResourcePage, error) {
	f.gotType = typeName
	f.gotNext = nextToken
	f.gotPageSize = pageSize
	return awsclient.ResourcePage{IDs: f.ids, Props: f.props, NextToken: f.next}, f.err
}

type fakeSchemaDescriber struct {
	gotType      string
	schema       string
	provisioning string
	err          error
}

func (f *fakeSchemaDescriber) DescribeType(ctx context.Context, typeName string) (typecache.Description, error) {
	f.gotType = typeName
	if f.err != nil {
		return typecache.Description{}, f.err
	}
	return typecache.Description{TypeName: typeName, Schema: f.schema, ProvisioningType: f.provisioning}, nil
}

// --- loadSsoAccountRolesCmd ------------------------------------------------

// tokenClient returns an ssoClient whose RetrieveToken succeeds in-memory (a
// non-empty, unexpired access token), so loadSsoAccountRolesCmd can be tested without
// hitting OIDC. An empty token forces RetrieveToken to fail.
func tokenClient(token string) *ssoClient {
	return &ssoClient{
		accessToken:  token,
		refreshToken: "refresh",
		tokenExpires: time.Now().Add(time.Hour),
	}
}

func TestLoadSsoAccountRolesCmd_Success(t *testing.T) {
	c := tokenClient("access-tok")
	lister := &fakeAccountLister{items: []list.Item{
		accountRoleItem{accountID: "123", accountName: "Acme", roleName: "Admin"},
	}}
	msg := loadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)()

	got, ok := msg.(ssoAccountRolesLoadedMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesLoadedMsg", msg)
	}
	if got.ssoRegistrationID != "corp-sso" {
		t.Fatalf("ssoRegistrationID = %q, want corp-sso", got.ssoRegistrationID)
	}
	if got.fingerprint != "fp" {
		t.Fatalf("fingerprint = %q, want fp", got.fingerprint)
	}
	if len(got.items) != 1 {
		t.Fatalf("got %d items, want 1", len(got.items))
	}
	if got.items[0].accountID != "123" || got.items[0].roleName != "Admin" {
		t.Fatalf("items = %#v", got.items)
	}
	// The retrieved token must be threaded to the lister.
	if lister.gotToken != "access-tok" {
		t.Errorf("lister got token %q, want access-tok", lister.gotToken)
	}
	if got.creds.AccessToken != "access-tok" || got.creds.RefreshToken != "refresh" {
		t.Fatalf("loaded creds snapshot = %#v", got.creds)
	}
}

func TestStreamSsoAccountRolesCmdEmitsBatchesThenDone(t *testing.T) {
	c := tokenClient("access-token")
	lister := &fakeStreamingAccountLister{batches: [][]awsclient.AccountRole{
		{{AccountID: "123456789012", AccountName: "Production", RoleName: "Admin"}},
		{{AccountID: "210987654321", AccountName: "Shared", RoleName: "ReadOnly"}},
	}}

	first, ok := streamSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(ssoAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesStreamMsg", first)
	}
	if first.event.done || first.event.err != nil || len(first.event.items) != 1 || first.event.items[0].accountID != "123456789012" || first.event.accountsDiscovered != 1 || first.event.accountsCompleted != 1 {
		t.Fatalf("first event = %#v, want first account role batch", first.event)
	}
	if lister.gotToken != "access-token" {
		t.Fatalf("token = %q, want access-token", lister.gotToken)
	}

	second, ok := waitForSsoAccountRolesStream(first.events)().(ssoAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesStreamMsg", second)
	}
	if second.event.done || second.event.err != nil || len(second.event.items) != 1 || second.event.items[0].accountID != "210987654321" || second.event.accountsDiscovered != 1 || second.event.accountsCompleted != 1 {
		t.Fatalf("second event = %#v, want second account role batch", second.event)
	}

	done, ok := waitForSsoAccountRolesStream(second.events)().(ssoAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesStreamMsg", done)
	}
	if !done.event.done || done.event.err != nil {
		t.Fatalf("done event = %#v, want terminal success", done.event)
	}
}

// panickingAccountLister stands in for an AWS pagination bug: the stream
// goroutine must recover and surface the panic as a stream error event rather
// than crashing the program (runSsoAccountRolesStream's recovery invariant).
type panickingAccountLister struct{}

func (panickingAccountLister) ListAccountsAndRoles(context.Context, string) ([]awsclient.AccountRole, error) {
	panic("account listing exploded")
}

func TestStreamSsoAccountRolesCmdRecoversPanic(t *testing.T) {
	c := tokenClient("access-token")

	first, ok := streamSsoAccountRolesCmd("corp-sso", "fp", c, panickingAccountLister{}, nil)().(ssoAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesStreamMsg", first)
	}
	if first.event.err == nil || !strings.Contains(first.event.err.Error(), "panicked") {
		t.Fatalf("first event = %#v, want stream error carrying the recovered panic", first.event)
	}
	if first.event.ssoRegistrationID != "corp-sso" || first.event.fingerprint != "fp" {
		t.Fatalf("error event routing = %#v, want id corp-sso fingerprint fp", first.event)
	}

	done, ok := waitForSsoAccountRolesStream(first.events)().(ssoAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesStreamMsg", done)
	}
	if !done.event.done || done.event.err != nil {
		t.Fatalf("done event = %#v, want terminal done after channel close", done.event)
	}
}

func TestLoadSsoAccountRolesCmd_ReturnsRefreshedCreds(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(in *ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		if got := aws.ToString(in.RefreshToken); got != "old-refresh" {
			t.Fatalf("refresh token sent = %q, want old-refresh", got)
		}
		return &ssooidc.CreateTokenOutput{
			AccessToken:  aws.String("new-access"),
			RefreshToken: aws.String("new-refresh"),
			ExpiresIn:    3600,
		}, nil
	}}
	c := &ssoClient{
		clientID:            "client",
		clientSecret:        "secret",
		registrationExpires: time.Now().Add(time.Hour),
		accessToken:         "old-access",
		refreshToken:        "old-refresh",
		tokenExpires:        time.Now().Add(-time.Minute),
		oidc:                oidc,
	}
	lister := &fakeAccountLister{items: []list.Item{
		accountRoleItem{accountID: "123", accountName: "Acme", roleName: "Admin"},
	}}

	got, ok := loadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(ssoAccountRolesLoadedMsg)
	if !ok {
		t.Fatal("want ssoAccountRolesLoadedMsg")
	}
	if lister.gotToken != "new-access" {
		t.Fatalf("lister got token %q, want new-access", lister.gotToken)
	}
	if got.creds.AccessToken != "new-access" || got.creds.RefreshToken != "new-refresh" {
		t.Fatalf("loaded creds snapshot = %#v", got.creds)
	}
}

func TestLoadSsoAccountRolesCmd_TokenError(t *testing.T) {
	c := tokenClient("") // empty access token -> RetrieveToken fails before listing
	lister := &fakeAccountLister{}
	got, ok := loadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(ssoAccountRolesLoadErrMsg)
	if !ok {
		t.Fatal("want ssoAccountRolesLoadErrMsg when token retrieval fails")
	}
	if got.ssoRegistrationID != "corp-sso" {
		t.Fatalf("ssoRegistrationID = %q, want corp-sso", got.ssoRegistrationID)
	}
	if lister.gotToken != "" {
		t.Error("lister should not be called when token retrieval fails")
	}
}

func TestLoadSsoAccountRolesCmd_ListerError(t *testing.T) {
	c := tokenClient("access-tok")
	lister := &fakeAccountLister{err: errors.New("list accounts: boom")}
	got, ok := loadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(ssoAccountRolesLoadErrMsg)
	if !ok {
		t.Fatal("want ssoAccountRolesLoadErrMsg when lister fails")
	}
	if got.ssoRegistrationID != "corp-sso" {
		t.Fatalf("ssoRegistrationID = %q, want corp-sso", got.ssoRegistrationID)
	}
}

// --- loadResourceTypesCmd --------------------------------------------------

func TestLoadResourceTypesCmd_Success(t *testing.T) {
	lister := &fakeTypeLister{items: []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}}
	msg := loadResourceTypesCmd(lister, nil, "123", "us-east-1", "123/us-east-1")()

	got, ok := msg.(resourceTypesLoadedMsg)
	if !ok {
		t.Fatalf("got %T, want resourceTypesLoadedMsg", msg)
	}
	if got.scopeKey != "123/us-east-1" {
		t.Errorf("scopeKey = %q, want 123/us-east-1", got.scopeKey)
	}
	if len(got.items) != 1 || got.items[0].(resourceTypeItem).typeName != "AWS::S3::Bucket" {
		t.Errorf("items = %v, want [AWS::S3::Bucket]", got.items)
	}
}

func TestLoadResourceTypesCmd_Error(t *testing.T) {
	lister := &fakeTypeLister{err: errors.New("boom")}
	if _, ok := loadResourceTypesCmd(lister, nil, "123", "us-east-1", "123/us-east-1")().(errMsg); !ok {
		t.Fatal("want errMsg on lister error")
	}
}

// --- scope cache: discovery rows served from disk + written through ---------

func TestLoadResourceTypesCmd_ServedFromGlobalCache(t *testing.T) {
	sc, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.PutGlobalTypes([]string{"AWS::S3::Bucket"}); err != nil {
		t.Fatal(err)
	}
	lister := &fakeTypeLister{err: errors.New("network must not be hit on a cache hit")}
	msg := loadResourceTypesCmd(lister, sc, "123", "us-east-1", "123/us-east-1")()
	got, ok := msg.(resourceTypesLoadedMsg)
	if !ok {
		t.Fatalf("got %T, want resourceTypesLoadedMsg", msg)
	}
	if got.scopeKey != "123/us-east-1" || len(got.items) != 1 || got.items[0].(resourceTypeItem).typeName != "AWS::S3::Bucket" {
		t.Errorf("cache hit did not serve cached types: %+v", got)
	}
	if _, ok := loadResourceTypesCmd(lister, sc, "123", "eu-west-1", "123/eu-west-1")().(resourceTypesLoadedMsg); !ok {
		t.Error("global cache should serve a different account/region without hitting the lister")
	}
}

func TestLoadResourceTypesCmd_MissWritesThrough(t *testing.T) {
	sc, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	lister := &fakeTypeLister{items: []list.Item{resourceTypeItem{typeName: "AWS::SQS::Queue"}}}
	if _, ok := loadResourceTypesCmd(lister, sc, "123", "us-east-1", "123/us-east-1")().(resourceTypesLoadedMsg); !ok {
		t.Fatal("want resourceTypesLoadedMsg on miss")
	}
	if names, ok := sc.GetGlobalTypes(); !ok || len(names) != 1 || names[0] != "AWS::SQS::Queue" {
		t.Errorf("miss did not populate the types cache: ok=%v names=%v", ok, names)
	}
}

func TestLoadSsoAccountRolesCmd_WritesCache(t *testing.T) {
	sc, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	c := tokenClient("access-tok")
	lister := &fakeAccountLister{items: []list.Item{
		accountRoleItem{accountID: "123", accountName: "Acme", roleName: "Admin"},
	}}
	if _, ok := loadSsoAccountRolesCmd("corp-sso", "fp", c, lister, sc)().(ssoAccountRolesLoadedMsg); !ok {
		t.Fatal("want ssoAccountRolesLoadedMsg")
	}
	cached, ok := sc.GetAccountRoles("corp-sso", "fp")
	if !ok || len(cached) != 1 || cached[0].AccountID != "123" || cached[0].RoleName != "Admin" {
		t.Fatalf("cached account roles = %#v ok=%v", cached, ok)
	}
}

func TestLoadCredentialRegionsCmd_SuccessWritesCache(t *testing.T) {
	sc, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}}
	lister := &fakeRegionLister{items: []regionItem{
		{name: "us-east-1", optStatus: "ENABLED_BY_DEFAULT"},
		{name: "us-west-2", optStatus: "ENABLED"},
	}}
	cmd := loadCredentialRegionsCmd(
		"sdk",
		"fp",
		resolver,
		func(got credentialResolution) regionLister {
			if got.Provider == nil {
				t.Fatal("credential resolution was not passed to region lister factory")
			}
			return lister
		},
		sc,
	)
	msg := cmd()

	got, ok := msg.(credentialRegionsLoadedMsg)
	if !ok {
		t.Fatalf("got %T, want credentialRegionsLoadedMsg", msg)
	}
	if got.credentialContextID != "sdk" || got.fingerprint != "fp" {
		t.Fatalf("loaded attribution = %#v", got)
	}
	if len(got.items) != 2 || got.items[0].name != "us-east-1" || got.items[1].name != "us-west-2" {
		t.Fatalf("region items = %#v", got.items)
	}
	cached, ok := sc.GetCredentialRegions("sdk", "fp")
	if !ok || len(cached) != 2 || cached[1].Name != "us-west-2" {
		t.Fatalf("cached regions = %#v ok=%v", cached, ok)
	}
}

func TestLoadCredentialRegionsCmd_Error(t *testing.T) {
	resolver := &fakeCredentialResolver{err: errors.New("resolve failed")}
	got, ok := loadCredentialRegionsCmd("sdk", "fp", resolver, nil, nil)().(credentialRegionsLoadErrMsg)
	if !ok {
		t.Fatal("want credentialRegionsLoadErrMsg")
	}
	if got.credentialContextID != "sdk" || got.fingerprint != "fp" {
		t.Fatalf("error attribution = %#v", got)
	}
}

// --- loadResourcesCmd ------------------------------------------------------

func TestLoadResourcesCmd_Success(t *testing.T) {
	next := "tok"
	scope := resourceContextBrowseScope("east")
	lister := &fakeResourceLister{
		ids:   []string{"i-1", "i-2"},
		props: []string{`{"Arn":"a1"}`, `{"Arn":"a2"}`},
		next:  &next,
	}
	msg := browse.LoadPage(lister, 7, "AWS::EC2::Instance", scope, nil, 25)()

	got, ok := msg.(browse.PageMsg)
	if !ok {
		t.Fatalf("got %T, want browse.PageMsg", msg)
	}
	if got.Stamp.Gen != 7 {
		t.Errorf("gen = %d, want 7 (captured at enqueue)", got.Stamp.Gen)
	}
	if got.Stamp.TypeName != "AWS::EC2::Instance" {
		t.Errorf("typeName = %q", got.Stamp.TypeName)
	}
	if got.Stamp.Scope.CacheKey() != "resourceContext:east" {
		t.Errorf("stamped scope = %q", got.Stamp.Scope.CacheKey())
	}
	if got.RowScope.CacheKey() != "resourceContext:east" {
		t.Errorf("RowScope = %q", got.RowScope.CacheKey())
	}
	if len(got.IDs) != 2 || got.IDs[0] != "i-1" {
		t.Errorf("IDs = %v", got.IDs)
	}
	if got.NextToken == nil || *got.NextToken != "tok" {
		t.Errorf("NextToken = %v, want tok", got.NextToken)
	}
	if lister.gotPageSize != 25 {
		t.Errorf("pageSize passed = %d, want 25", lister.gotPageSize)
	}
}

func TestLoadResourcesCmd_DefaultPageSize(t *testing.T) {
	lister := &fakeResourceLister{}
	browse.LoadPage(lister, 1, "AWS::EC2::Instance", resourceContextBrowseScope("east"), nil, 0)()
	if lister.gotPageSize != 25 {
		t.Errorf("pageSize = %d, want 25 (default applied for <=0)", lister.gotPageSize)
	}
}

func TestLoadResourcesCmd_Error(t *testing.T) {
	lister := &fakeResourceLister{err: errors.New("not listable")}
	msg := browse.LoadPage(lister, 3, "AWS::EC2::Instance", resourceContextBrowseScope("east"), nil, 25)()
	got, ok := msg.(browse.PageErrMsg)
	if !ok {
		t.Fatalf("got %T, want browse.PageErrMsg on lister error", msg)
	}
	if got.Stamp.Gen != 3 {
		t.Errorf("gen = %d, want 3 (carried so only the current page load clears loading)", got.Stamp.Gen)
	}
}

// --- loadResourceSchemaCmd -------------------------------------------------

func TestLoadResourceSchemaCmd_Success(t *testing.T) {
	// Columns are now derived from the fetched schema (ParseSchemaProperties sorts).
	d := &fakeSchemaDescriber{schema: `{"properties":{"Arn":{},"BucketName":{}}}`}
	msg := browse.LoadSchemaColumns(d, nil, "AWS::S3::Bucket", "123/us-east-1")()

	got, ok := msg.(browse.SchemaColumnsMsg)
	if !ok {
		t.Fatalf("got %T, want browse.SchemaColumnsMsg", msg)
	}
	if got.TypeName != "AWS::S3::Bucket" || got.ScopeKey != "123/us-east-1" {
		t.Errorf("attribution wrong: %q / %q", got.TypeName, got.ScopeKey)
	}
	if len(got.Columns) != 2 || got.Columns[0] != "Arn" {
		t.Errorf("Columns = %v, want [Arn BucketName]", got.Columns)
	}
}

// On a describer error, the schema loader emits a fallback signal
// (columns=nil) inside a browse.SchemaColumnsMsg — NOT an errMsg — so the picker falls
// back to observed keys instead of surfacing a failure.
func TestLoadResourceSchemaCmd_ErrorYieldsNilColumns(t *testing.T) {
	d := &fakeSchemaDescriber{err: errors.New("describe failed")}
	msg := browse.LoadSchemaColumns(d, nil, "AWS::S3::Bucket", "123/us-east-1")()

	got, ok := msg.(browse.SchemaColumnsMsg)
	if !ok {
		t.Fatalf("got %T, want browse.SchemaColumnsMsg (fallback), not errMsg", msg)
	}
	if got.Columns != nil {
		t.Errorf("Columns = %v, want nil (fallback signal)", got.Columns)
	}
	if got.TypeName != "AWS::S3::Bucket" || got.ScopeKey != "123/us-east-1" {
		t.Errorf("attribution lost on fallback: %q / %q", got.TypeName, got.ScopeKey)
	}
}

// A nil-columns, nil-error result (schema present but empty/unparseable) also
// surfaces as the fallback signal.
func TestLoadResourceSchemaCmd_EmptyColumns(t *testing.T) {
	// Schema present but with no properties → ParseSchemaProperties yields nil.
	d := &fakeSchemaDescriber{schema: `{}`}
	got := browse.LoadSchemaColumns(d, nil, "AWS::S3::Bucket", "123/us-east-1")().(browse.SchemaColumnsMsg)
	if got.Columns != nil {
		t.Errorf("Columns = %v, want nil", got.Columns)
	}
}

// --- context-deadline path -------------------------------------------------
//
// Every scope loader bounds its AWS call with context.WithTimeout(...,
// awsCallTimeout) (commands.go). These tests exercise that the loader (a) plumbs
// the bounded ctx through to the lister, and (b) surfaces a context-cancelled /
// deadline-exceeded error as an errMsg (or, for the resources loader, a
// browse.PageErrMsg) rather than hanging.
//
// awsCallTimeout is a package const (30s) with no per-test injection seam, so we
// don't wait for the real deadline. Instead each blocking fake derives a tiny
// (1ms) child deadline from the ctx the loader handed it and returns ctx.Err()
// when it fires — modeling exactly what the AWS SDK does when the loader's
// bounded ctx expires mid-call (it observes Done and returns the context error).
// The fake honors the parent ctx too: if the loader's own deadline (or a
// cancel) fired first, the child Done fires first and the parent's error wins.
// This keeps the test deterministic and sub-millisecond.

// blockUntilDeadline waits on a 1ms child deadline derived from ctx, then
// returns the resulting context error. If the parent ctx is cancelled sooner,
// that error is returned instead (parentErr takes precedence over the child's
// own deadline). Either way the returned error satisfies
// errors.Is(err, context.DeadlineExceeded) or context.Canceled.
func blockUntilDeadline(ctx context.Context) error {
	child, cancel := context.WithTimeout(ctx, time.Millisecond)
	defer cancel()
	<-child.Done()
	if parentErr := ctx.Err(); parentErr != nil {
		return parentErr
	}
	return child.Err()
}

type blockingAccountLister struct{ called bool }

func (f *blockingAccountLister) ListAccountsAndRoles(ctx context.Context, _ string) ([]awsclient.AccountRole, error) {
	f.called = true
	return nil, blockUntilDeadline(ctx)
}

type blockingResourceLister struct{ called bool }

func (f *blockingResourceLister) ListResources(ctx context.Context, _ string, _ *string, _ int) (awsclient.ResourcePage, error) {
	f.called = true
	return awsclient.ResourcePage{}, blockUntilDeadline(ctx)
}

func TestLoadSsoAccountRolesCmd_DeadlineExceeded(t *testing.T) {
	c := tokenClient("access-tok") // token retrieval succeeds; the listing call is what blocks
	lister := &blockingAccountLister{}
	msg := loadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)()

	e, ok := msg.(ssoAccountRolesLoadErrMsg)
	if !ok {
		t.Fatalf("got %T, want ssoAccountRolesLoadErrMsg on context deadline", msg)
	}
	if !lister.called {
		t.Error("lister was never invoked; the bounded ctx was not plumbed through")
	}
	if !errors.Is(e.err, context.DeadlineExceeded) && !errors.Is(e.err, context.Canceled) {
		t.Errorf("err = %v, want a context deadline/cancelled error", e.err)
	}
}

func TestLoadResourcesCmd_DeadlineExceeded(t *testing.T) {
	lister := &blockingResourceLister{}
	msg := browse.LoadPage(lister, 9, "AWS::EC2::Instance", resourceContextBrowseScope("east"), nil, 25)()

	// The resources loader surfaces failures as the discriminated
	// browse.PageErrMsg (carrying gen), not the generic errMsg.
	got, ok := msg.(browse.PageErrMsg)
	if !ok {
		t.Fatalf("got %T, want browse.PageErrMsg on context deadline", msg)
	}
	if !lister.called {
		t.Error("lister was never invoked; the bounded ctx was not plumbed through")
	}
	if got.Stamp.Gen != 9 {
		t.Errorf("gen = %d, want 9 (carried so only the current load clears loading)", got.Stamp.Gen)
	}
	if !errors.Is(got.Err, context.DeadlineExceeded) && !errors.Is(got.Err, context.Canceled) {
		t.Errorf("Err = %v, want a context deadline/cancelled error", got.Err)
	}
}

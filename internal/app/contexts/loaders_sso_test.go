package contexts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

type fakeAccountLister struct {
	gotToken string
	items    []list.Item
	err      error
}

func (f *fakeAccountLister) ListAccountsAndRoles(ctx context.Context, token string) ([]awsclient.AccountRole, error) {
	f.gotToken = token
	roles := make([]awsclient.AccountRole, 0, len(f.items))
	for _, item := range f.items {
		if it, ok := item.(AccountRoleItem); ok {
			roles = append(roles, awsclient.AccountRole{AccountID: it.AccountID, AccountName: it.AccountName, RoleName: it.RoleName})
		}
	}
	return roles, f.err
}

type fakeRegionLister struct {
	items []RegionItem
	err   error
}

func (f *fakeRegionLister) ListRegions(ctx context.Context) ([]awsclient.Region, error) {
	regions := make([]awsclient.Region, 0, len(f.items))
	for _, item := range f.items {
		regions = append(regions, awsclient.Region{Name: item.Name, OptStatus: item.OptStatus})
	}
	return regions, f.err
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

// panickingAccountLister stands in for an AWS pagination bug: the stream
// goroutine must recover and surface the panic as a stream error event rather
// than crashing the program (runSsoAccountRolesStream's recovery invariant).
type panickingAccountLister struct{}

func (panickingAccountLister) ListAccountsAndRoles(context.Context, string) ([]awsclient.AccountRole, error) {
	panic("account listing exploded")
}

// tokenClient returns an SSOClient whose RetrieveToken succeeds in-memory (a
// non-empty, unexpired access token), so LoadSsoAccountRolesCmd can be tested without
// hitting OIDC. An empty token forces RetrieveToken to fail.
func tokenClient(token string) *SSOClient {
	return NewSSOClientFromCreds("", "", config.SSOCreds{
		AccessToken:  token,
		RefreshToken: "refresh",
		TokenExpires: time.Now().Add(time.Hour),
	})
}

func TestLoadSsoAccountRolesCmd_Success(t *testing.T) {
	c := tokenClient("access-tok")
	lister := &fakeAccountLister{items: []list.Item{
		AccountRoleItem{AccountID: "123", AccountName: "Acme", RoleName: "Admin"},
	}}
	msg := LoadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)()

	got, ok := msg.(SSOAccountRolesLoadedMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesLoadedMsg", msg)
	}
	if got.SSORegistrationID != "corp-sso" {
		t.Fatalf("ssoRegistrationID = %q, want corp-sso", got.SSORegistrationID)
	}
	if got.Fingerprint != "fp" {
		t.Fatalf("fingerprint = %q, want fp", got.Fingerprint)
	}
	if len(got.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(got.Items))
	}
	if got.Items[0].AccountID != "123" || got.Items[0].RoleName != "Admin" {
		t.Fatalf("items = %#v", got.Items)
	}
	// The retrieved token must be threaded to the lister.
	if lister.gotToken != "access-tok" {
		t.Errorf("lister got token %q, want access-tok", lister.gotToken)
	}
	if got.Creds.AccessToken != "access-tok" || got.Creds.RefreshToken != "refresh" {
		t.Fatalf("loaded creds snapshot = %#v", got.Creds)
	}
}

func TestStreamSsoAccountRolesCmdEmitsBatchesThenDone(t *testing.T) {
	c := tokenClient("access-token")
	lister := &fakeStreamingAccountLister{batches: [][]awsclient.AccountRole{
		{{AccountID: "123456789012", AccountName: "Production", RoleName: "Admin"}},
		{{AccountID: "210987654321", AccountName: "Shared", RoleName: "ReadOnly"}},
	}}

	first, ok := StreamSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(SSOAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesStreamMsg", first)
	}
	if first.Event.Done || first.Event.Err != nil || len(first.Event.Items) != 1 || first.Event.Items[0].AccountID != "123456789012" || first.Event.AccountsDiscovered != 1 || first.Event.AccountsCompleted != 1 {
		t.Fatalf("first event = %#v, want first account role batch", first.Event)
	}
	if lister.gotToken != "access-token" {
		t.Fatalf("token = %q, want access-token", lister.gotToken)
	}

	second, ok := WaitForSsoAccountRolesStream(first.Events)().(SSOAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesStreamMsg", second)
	}
	if second.Event.Done || second.Event.Err != nil || len(second.Event.Items) != 1 || second.Event.Items[0].AccountID != "210987654321" || second.Event.AccountsDiscovered != 1 || second.Event.AccountsCompleted != 1 {
		t.Fatalf("second event = %#v, want second account role batch", second.Event)
	}

	done, ok := WaitForSsoAccountRolesStream(second.Events)().(SSOAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesStreamMsg", done)
	}
	if !done.Event.Done || done.Event.Err != nil {
		t.Fatalf("done event = %#v, want terminal success", done.Event)
	}
}

func TestStreamSsoAccountRolesCmdRecoversPanic(t *testing.T) {
	c := tokenClient("access-token")

	first, ok := StreamSsoAccountRolesCmd("corp-sso", "fp", c, panickingAccountLister{}, nil)().(SSOAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesStreamMsg", first)
	}
	if first.Event.Err == nil || !strings.Contains(first.Event.Err.Error(), "panicked") {
		t.Fatalf("first event = %#v, want stream error carrying the recovered panic", first.Event)
	}
	if first.Event.SSORegistrationID != "corp-sso" || first.Event.Fingerprint != "fp" {
		t.Fatalf("error event routing = %#v, want id corp-sso fingerprint fp", first.Event)
	}

	done, ok := WaitForSsoAccountRolesStream(first.Events)().(SSOAccountRolesStreamMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesStreamMsg", done)
	}
	if !done.Event.Done || done.Event.Err != nil {
		t.Fatalf("done event = %#v, want terminal done after channel close", done.Event)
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
	c := &SSOClient{
		clientID:            "client",
		clientSecret:        "secret",
		registrationExpires: time.Now().Add(time.Hour),
		accessToken:         "old-access",
		refreshToken:        "old-refresh",
		tokenExpires:        time.Now().Add(-time.Minute),
		oidc:                oidc,
	}
	lister := &fakeAccountLister{items: []list.Item{
		AccountRoleItem{AccountID: "123", AccountName: "Acme", RoleName: "Admin"},
	}}

	got, ok := LoadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(SSOAccountRolesLoadedMsg)
	if !ok {
		t.Fatal("want SSOAccountRolesLoadedMsg")
	}
	if lister.gotToken != "new-access" {
		t.Fatalf("lister got token %q, want new-access", lister.gotToken)
	}
	if got.Creds.AccessToken != "new-access" || got.Creds.RefreshToken != "new-refresh" {
		t.Fatalf("loaded creds snapshot = %#v", got.Creds)
	}
}

func TestLoadSsoAccountRolesCmd_TokenError(t *testing.T) {
	c := tokenClient("") // empty access token -> RetrieveToken fails before listing
	lister := &fakeAccountLister{}
	got, ok := LoadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(SSOAccountRolesLoadErrMsg)
	if !ok {
		t.Fatal("want SSOAccountRolesLoadErrMsg when token retrieval fails")
	}
	if got.SSORegistrationID != "corp-sso" {
		t.Fatalf("ssoRegistrationID = %q, want corp-sso", got.SSORegistrationID)
	}
	if lister.gotToken != "" {
		t.Error("lister should not be called when token retrieval fails")
	}
}

func TestLoadSsoAccountRolesCmd_ListerError(t *testing.T) {
	c := tokenClient("access-tok")
	lister := &fakeAccountLister{err: errors.New("list accounts: boom")}
	got, ok := LoadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)().(SSOAccountRolesLoadErrMsg)
	if !ok {
		t.Fatal("want SSOAccountRolesLoadErrMsg when lister fails")
	}
	if got.SSORegistrationID != "corp-sso" {
		t.Fatalf("ssoRegistrationID = %q, want corp-sso", got.SSORegistrationID)
	}
}

// --- loadResourceTypesCmd --------------------------------------------------

func TestLoadSsoAccountRolesCmd_WritesCache(t *testing.T) {
	sc, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	c := tokenClient("access-tok")
	lister := &fakeAccountLister{items: []list.Item{
		AccountRoleItem{AccountID: "123", AccountName: "Acme", RoleName: "Admin"},
	}}
	if _, ok := LoadSsoAccountRolesCmd("corp-sso", "fp", c, lister, sc)().(SSOAccountRolesLoadedMsg); !ok {
		t.Fatal("want SSOAccountRolesLoadedMsg")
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
	lister := &fakeRegionLister{items: []RegionItem{
		{Name: "us-east-1", OptStatus: "ENABLED_BY_DEFAULT"},
		{Name: "us-west-2", OptStatus: "ENABLED"},
	}}
	cmd := LoadCredentialRegionsCmd(
		"sdk",
		"fp",
		resolver,
		func(got CredentialResolution) awsclient.RegionLister {
			if got.Provider == nil {
				t.Fatal("credential resolution was not passed to region lister factory")
			}
			return lister
		},
		sc,
	)
	msg := cmd()

	got, ok := msg.(CredentialRegionsLoadedMsg)
	if !ok {
		t.Fatalf("got %T, want CredentialRegionsLoadedMsg", msg)
	}
	if got.CredentialContextID != "sdk" || got.Fingerprint != "fp" {
		t.Fatalf("loaded attribution = %#v", got)
	}
	if len(got.Items) != 2 || got.Items[0].Name != "us-east-1" || got.Items[1].Name != "us-west-2" {
		t.Fatalf("region items = %#v", got.Items)
	}
	cached, ok := sc.GetCredentialRegions("sdk", "fp")
	if !ok || len(cached) != 2 || cached[1].Name != "us-west-2" {
		t.Fatalf("cached regions = %#v ok=%v", cached, ok)
	}
}

func TestLoadCredentialRegionsCmd_Error(t *testing.T) {
	resolver := &fakeCredentialResolver{err: errors.New("resolve failed")}
	got, ok := LoadCredentialRegionsCmd("sdk", "fp", resolver, nil, nil)().(CredentialRegionsLoadErrMsg)
	if !ok {
		t.Fatal("want CredentialRegionsLoadErrMsg")
	}
	if got.CredentialContextID != "sdk" || got.Fingerprint != "fp" {
		t.Fatalf("error attribution = %#v", got)
	}
}

// --- loadResourcesCmd ------------------------------------------------------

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

func TestLoadSsoAccountRolesCmd_DeadlineExceeded(t *testing.T) {
	c := tokenClient("access-tok") // token retrieval succeeds; the listing call is what blocks
	lister := &blockingAccountLister{}
	msg := LoadSsoAccountRolesCmd("corp-sso", "fp", c, lister, nil)()

	e, ok := msg.(SSOAccountRolesLoadErrMsg)
	if !ok {
		t.Fatalf("got %T, want SSOAccountRolesLoadErrMsg on context deadline", msg)
	}
	if !lister.called {
		t.Error("lister was never invoked; the bounded ctx was not plumbed through")
	}
	if !errors.Is(e.Err, context.DeadlineExceeded) && !errors.Is(e.Err, context.Canceled) {
		t.Errorf("err = %v, want a context deadline/cancelled error", e.Err)
	}
}

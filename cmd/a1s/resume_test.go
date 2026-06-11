package main

import (
	"context"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// completeConfig is a persisted v3 config with a full active resource target.
func completeConfig() config.Config {
	return config.Config{
		Version: config.CurrentConfigVersion,
		Credentials: []config.Credential{
			{
				ID:       "sso-prod",
				Alias:    "prod-sso",
				Provider: config.CredentialProviderSSORegistration,
				SSORegistration: &config.SSORegistrationCredentialProvider{
					StartURL: "https://acme.awsapps.com/start",
					Region:   "us-east-1",
				},
			},
			{
				ID:       "prod-admin",
				Alias:    "prod-admin",
				Provider: config.CredentialProviderSSORole,
				SSORole: &config.SSORoleCredentialProvider{
					RegistrationCredentialID: "sso-prod",
					AccountID:                "111111111111",
					AccountName:              "Production",
					RoleName:                 "AdministratorAccess",
				},
			},
		},
		RegionScopes: []config.RegionScope{{
			ID:           "prod-west",
			Alias:        "prod-west",
			CredentialID: "prod-admin",
			Region:       "us-west-2",
		}},
		ScopeAliasReservations: []config.ScopeAliasReservation{{
			Alias:     "prod-west",
			OwnerKind: config.AliasOwnerRegionScope,
			OwnerID:   "prod-west",
		}},
		ActiveScope: config.ActiveScope{
			Kind:         config.ScopeKindRegion,
			ID:           "prod-west",
			ResourceType: "AWS::S3::Bucket",
		},
	}
}

// validCreds is sensitive material with an unexpired SSO registration token.
func validCreds() config.Creds {
	return config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": {
			ClientID:            "client-abc",
			ClientSecret:        "secret-xyz",
			RegistrationExpires: time.Now().Add(time.Hour),
			AccessToken:         "access-tok",
			RefreshToken:        "refresh-tok",
			TokenExpires:        time.Now().Add(time.Hour),
		},
	}}
}

func activeTargetResourceConfig() config.Config {
	return config.Config{
		Version: config.CurrentConfigVersion,
		Credentials: []config.Credential{{
			ID:       "sdk",
			Provider: config.CredentialProviderSDKProfile,
		}},
		RegionScopes: []config.RegionScope{{
			ID:           "east",
			Alias:        "east",
			CredentialID: "sdk",
			Region:       "us-east-1",
		}},
		ActiveScope: config.ActiveScope{
			Kind:         config.ScopeKindRegion,
			ID:           "east",
			ResourceType: "AWS::S3::Bucket",
		},
	}
}

func activeTargetGroupConfig() config.Config {
	cfg := activeTargetResourceConfig()
	cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
		ID:           "west",
		Alias:        "west",
		CredentialID: "sdk",
		Region:       "us-west-2",
	})
	cfg.GroupScopes = []config.GroupScope{{
		ID:             "both",
		Alias:          "both",
		RegionScopeIDs: []config.RegionScopeID{"west", "east"},
	}}
	cfg.ActiveScope = config.ActiveScope{
		Kind:         config.ScopeKindGroup,
		ID:           "both",
		ResourceType: "AWS::S3::Bucket",
	}
	return cfg
}

// TestResume_CompleteContext: with a valid token and a fully persisted scope,
// launch resumes straight to the resource list with the scope restored.
func TestResume_ActiveA1SSSOResourceTarget(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, completeConfig(), validCreds())
	m = step(m, resumeSessionMsg{})

	if m.state != screenResourceList {
		t.Errorf("state = %v, want screenResourceList", m.state)
	}
	if m.aws == nil {
		t.Fatal("aws session not initialized")
	}
	if got, want := m.aws.region, "us-west-2"; got != want {
		t.Errorf("aws.region = %q, want %q", got, want)
	}
	if got, want := m.aws.typeName, "AWS::S3::Bucket"; got != want {
		t.Errorf("aws.typeName = %q, want %q", got, want)
	}
	if m.activeRegionScope == nil || m.activeRegionScope.Credentials() == nil {
		t.Error("resource context credentials provider not built on resume")
	}
	if got, want := m.browseScopeKey(), "resourceContext:prod-west"; got != want {
		t.Errorf("browseScopeKey = %q, want %q", got, want)
	}
}

func TestResume_IncompleteActiveScopeOpensScopeTable(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := completeConfig()
	cfg.ActiveScope.ResourceType = ""
	m := newModel(st, cfg, validCreds())
	m = step(m, resumeSessionMsg{})

	if m.state != screenContextTable {
		t.Errorf("state = %v, want screenContextTable", m.state)
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want none for scope table", m.overlay)
	}
	if m.contexts.Table.Kind != contexts.TableResources {
		t.Fatalf("context table kind = %v, want scopes", m.contexts.Table.Kind)
	}
}

// TestInit_ResumeTrigger: Init always returns the startup routing trigger. It
// also batches the streamed-detail waiter (which blocks on the fetcher channel),
// so we probe the batch's member commands rather than the batch result directly.
func TestInit_ResumeTrigger(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	m := newModel(st, completeConfig(), validCreds())
	if cmd := m.Init(); cmd == nil {
		t.Fatal("Init returned nil cmd with active target")
	} else if !batchProduces(cmd, func(msg tea.Msg) bool {
		_, ok := msg.(resumeSessionMsg)
		return ok
	}) {
		t.Errorf("Init cmd did not produce resumeSessionMsg")
	}

	cfg := completeConfig()
	cfg.ActiveScope.ResourceType = ""
	m2 := newModel(st, cfg, validCreds())
	if cmd := m2.Init(); cmd == nil {
		t.Fatal("Init returned nil cmd with incomplete active target")
	} else if !batchProduces(cmd, func(msg tea.Msg) bool {
		_, ok := msg.(resumeSessionMsg)
		return ok
	}) {
		t.Error("Init did not produce resumeSessionMsg without a complete active target")
	}
}

func TestInit_ActiveScopeResumeWithoutSsoCredentials(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, activeTargetResourceConfig(), config.Creds{})

	if cmd := m.Init(); cmd == nil {
		t.Fatal("Init returned nil cmd with activeTarget")
	} else if !batchProduces(cmd, func(msg tea.Msg) bool {
		_, ok := msg.(resumeSessionMsg)
		return ok
	}) {
		t.Errorf("Init cmd did not produce resumeSessionMsg for activeTarget")
	}
}

func TestResume_ActiveRegionScopeTarget(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := activeTargetResourceConfig()
	idx, issues := cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}}
	m := newModel(st, cfg, config.Creds{})
	m.contexts.Index = idx
	m.contexts.Runtime = contexts.NewRuntime(idx, resolver)

	m = step(m, resumeSessionMsg{})

	if m.state != screenResourceList {
		t.Fatalf("state = %v, want screenResourceList", m.state)
	}
	if m.activeRegionScope == nil || m.activeRegionScope.ID() != "east" {
		t.Fatalf("activeRegionScope = %#v, want east", m.activeRegionScope)
	}
	if m.browseRegionScopeID != "east" {
		t.Fatalf("browseRegionScopeID = %q, want east", m.browseRegionScopeID)
	}
	if got := m.browseScopeKey(); got != "resourceContext:east" {
		t.Fatalf("browseScopeKey = %q, want resourceContext:east", got)
	}
	if m.aws == nil || m.aws.region != "us-east-1" || m.aws.typeName != "AWS::S3::Bucket" {
		t.Fatalf("display aws session = %#v, want us-east-1/AWS::S3::Bucket", m.aws)
	}
	if m.aws.accountID != "123456789012" || m.aws.roleName != "Admin" {
		t.Fatalf("display identity = account %q role %q, want resolver identity", m.aws.accountID, m.aws.roleName)
	}
	if resolver.calls["sdk"] != 1 {
		t.Fatalf("resolver calls = %#v, want one sdk resolution", resolver.calls)
	}
}

func TestResume_ActiveGroupScopeTarget(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := activeTargetGroupConfig()
	idx, issues := cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}}
	m := newModel(st, cfg, config.Creds{})
	m.contexts.Index = idx
	m.contexts.Runtime = contexts.NewRuntime(idx, resolver)

	m = step(m, resumeSessionMsg{})

	if m.state != screenResourceList {
		t.Fatalf("state = %v, want screenResourceList", m.state)
	}
	if m.activeRegionScope != nil {
		t.Fatalf("activeRegionScope = %#v, want nil for group target", m.activeRegionScope)
	}
	if m.activeGroupScopeID != "both" {
		t.Fatalf("activeGroupScopeID = %q, want both", m.activeGroupScopeID)
	}
	if got := m.browseScopeKey(); got != "groupContext:both" {
		t.Fatalf("browseScopeKey = %q, want groupContext:both", got)
	}
	if got := []config.RegionScopeID{m.activeGroupMembers[0].ID(), m.activeGroupMembers[1].ID()}; !reflect.DeepEqual(got, []config.RegionScopeID{"west", "east"}) {
		t.Fatalf("activeGroupMembers = %v, want [west east]", got)
	}
	if m.groupBrowse.pageLoads != 2 {
		t.Fatalf("groupPageLoads = %d, want one first-page load per member", m.groupBrowse.pageLoads)
	}
	if m.aws == nil || m.aws.accountName != "both" || m.aws.roleName != "GroupScope" || m.aws.typeName != "AWS::S3::Bucket" {
		t.Fatalf("display aws session = %#v, want group display scope", m.aws)
	}
	if resolver.calls["sdk"] != 2 {
		t.Fatalf("resolver calls = %#v, want one fake resolution per member", resolver.calls)
	}
}

func TestResume_ActiveGroupScopeSDKProfileUsesSTSAccountForHeader(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := activeTargetGroupConfig()
	idx, issues := cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := contexts.NewCredentialResolver(idx, config.Creds{})
	resolver.SetSDKConfigLoader(func(context.Context, string) (aws.Config, error) {
		return aws.Config{Region: "us-west-2", Credentials: staticProvider("sdk-key")}, nil
	})
	stsClient := &fakeAssumeRoleClient{accountID: "123456789012"}
	resolver.SetSTSClientFactory(func(aws.Config) contexts.STSAPI {
		return stsClient
	})
	m := newModel(st, cfg, config.Creds{})
	m.contexts.Index = idx
	m.contexts.Runtime = contexts.NewRuntime(idx, resolver)

	m = step(m, resumeSessionMsg{})

	if got := m.headerAccountValue(); got != "1 account" {
		t.Fatalf("account header = %q, want 1 account", got)
	}
	if stsClient.identityCalls != 1 {
		t.Fatalf("GetCallerIdentity calls = %d, want one cached SDK identity lookup", stsClient.identityCalls)
	}
}

func TestInitResumeWithCachedContextDrainsIntoResourceList(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lister := &fakeResourceLister{
		ids:   []string{"bucket-a"},
		props: []string{`{"Arn":"arn:aws:s3:::bucket-a","Tags":"prod"}`},
	}
	m := newModelWithProviders(st, completeConfig(), validCreds(), providers{
		resources: func(*awsSession) resourceLister { return lister },
		schema:    func(*awsSession) schemaDescriber { return &fakeSchemaDescriber{} },
		detail:    func(*awsSession) fetch.DetailGetter { return newFakeGetter() },
	})

	m = newCommandHarness(t).drive(m, m.Init())

	if m.state != screenResourceList {
		t.Fatalf("state = %v, want screenResourceList", m.state)
	}
	if lister.gotType != "AWS::S3::Bucket" {
		t.Fatalf("resource lister type = %q, want AWS::S3::Bucket", lister.gotType)
	}
	if m.browse.List.Loading {
		t.Fatal("resource list is still marked loading")
	}
	if got, want := m.browse.List.IDs, []string{"bucket-a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	// Default columns are Identifier + Tags: the Arn property is present in
	// the fetched data but no longer rendered by default.
	wantRow := []string{"bucket-a", "prod"}
	if got := []string(m.browse.List.Rows[0]); !reflect.DeepEqual(got, wantRow) {
		t.Fatalf("row = %v, want %v", got, wantRow)
	}
}

// batchProduces reports whether cmd — possibly a tea.Batch — has a member command
// whose message satisfies pred. Each member is run with a short timeout so a
// blocking command (e.g. the detail waiter) is treated as "no match" rather than
// hanging the test.
func batchProduces(cmd tea.Cmd, pred func(tea.Msg) bool) bool {
	if cmd == nil {
		return false
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(200 * time.Millisecond):
		return false // blocked (e.g. the detail waiter)
	}
	switch t := msg.(type) {
	case tea.BatchMsg:
		for _, c := range t {
			if batchProduces(c, pred) {
				return true
			}
		}
		return false
	default:
		return pred(msg)
	}
}

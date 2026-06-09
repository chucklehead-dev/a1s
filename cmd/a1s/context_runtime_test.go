package main

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type fakeCredentialResolver struct {
	calls     map[config.CredentialID]int
	providers map[config.CredentialID]aws.CredentialsProvider
	err       error
}

func (r *fakeCredentialResolver) ResolveCredential(_ context.Context, id config.CredentialID) (credentialResolution, error) {
	if r.calls == nil {
		r.calls = map[config.CredentialID]int{}
	}
	r.calls[id]++
	if r.err != nil {
		return credentialResolution{}, r.err
	}
	provider := r.providers[id]
	return credentialResolution{
		Provider: provider,
		Identity: credentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderSDKProfile,
			AccountID:    "123456789012",
			AccountName:  "Production",
			RoleName:     "Admin",
		},
	}, nil
}

func staticProvider(accessKey string) aws.CredentialsProvider {
	return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: accessKey, SecretAccessKey: "secret", Source: "test"}, nil
	})
}

func contextRuntimeFixture(t *testing.T) (config.ScopeIndex, *fakeCredentialResolver) {
	t.Helper()
	cfg := config.Config{
		Credentials: []config.Credential{
			{ID: "east-creds", Provider: config.CredentialProviderSDKProfile},
			{ID: "west-creds", Provider: config.CredentialProviderSDKProfile},
		},
		RegionScopes: []config.RegionScope{
			{ID: "east", Alias: "east", CredentialID: "east-creds", Region: "us-east-1"},
			{ID: "west", Alias: "west", CredentialID: "west-creds", Region: "us-west-2"},
		},
		GroupScopes: []config.GroupScope{{
			ID:             "both",
			Alias:          "both",
			RegionScopeIDs: []config.RegionScopeID{"west", "east"},
		}},
		ScopeAliasReservations: []config.ScopeAliasReservation{
			{Alias: "east", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "east"},
			{Alias: "west", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "west"},
			{Alias: "both", OwnerKind: config.AliasOwnerGroupScope, OwnerID: "both"},
		},
	}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"east-creds": staticProvider("east-key"),
		"west-creds": staticProvider("west-key"),
	}}
	return idx, resolver
}

func TestContextRuntimeCachesRegionScopeResolution(t *testing.T) {
	idx, resolver := contextRuntimeFixture(t)
	rt := newContextRuntime(idx, resolver)

	first, err := rt.resourceContext(context.Background(), "east")
	if err != nil {
		t.Fatalf("resourceContext first: %v", err)
	}
	second, err := rt.resourceContext(context.Background(), "east")
	if err != nil {
		t.Fatalf("resourceContext second: %v", err)
	}
	if first != second {
		t.Fatal("resourceContext did not return cached runtime")
	}
	if resolver.calls["east-creds"] != 1 {
		t.Fatalf("credential resolver calls = %d, want 1", resolver.calls["east-creds"])
	}
	if first.scopeKey() != "east" {
		t.Fatalf("scopeKey = %q, want RegionScopeID", first.scopeKey())
	}
	if first.region() != "us-east-1" || first.alias() != "east" {
		t.Fatalf("runtime metadata = alias %q region %q", first.alias(), first.region())
	}
	if got := first.credentialIdentity(); got.CredentialID != "east-creds" || got.AccountID != "123456789012" {
		t.Fatalf("credential identity = %#v", got)
	}
}

func TestContextRuntimeGroupResolutionPreservesMemberOrder(t *testing.T) {
	idx, resolver := contextRuntimeFixture(t)
	rt := newContextRuntime(idx, resolver)

	members, err := rt.resourceContextsForTarget(context.Background(), config.ScopeRef{Kind: config.ScopeKindGroup, ID: "both"})
	if err != nil {
		t.Fatalf("resourceContextsForTarget: %v", err)
	}
	if got, want := []config.RegionScopeID{members[0].id(), members[1].id()}, []config.RegionScopeID{"west", "east"}; got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("member order = %v, want %v", got, want)
	}
	if resolver.calls["west-creds"] != 1 || resolver.calls["east-creds"] != 1 {
		t.Fatalf("resolver calls = %#v, want one per member credential context", resolver.calls)
	}
	again, err := rt.resourceContextsForTarget(context.Background(), config.ScopeRef{Kind: config.ScopeKindGroup, ID: "both"})
	if err != nil {
		t.Fatalf("resourceContextsForTarget again: %v", err)
	}
	if again[0] != members[0] || again[1] != members[1] {
		t.Fatal("group resolution did not reuse cached resource runtimes")
	}
	if resolver.calls["west-creds"] != 1 || resolver.calls["east-creds"] != 1 {
		t.Fatalf("resolver calls after cached group = %#v, want unchanged", resolver.calls)
	}
}

func TestContextRuntimeResolutionErrors(t *testing.T) {
	idx, resolver := contextRuntimeFixture(t)
	rt := newContextRuntime(idx, nil)
	if _, err := rt.resourceContext(context.Background(), "east"); err == nil {
		t.Fatal("nil resolver should fail")
	}

	rt = newContextRuntime(idx, resolver)
	if _, err := rt.resourceContext(context.Background(), "missing"); err == nil {
		t.Fatal("missing resource context should fail")
	}

	resolver.err = errors.New("denied")
	if _, err := rt.resourceContext(context.Background(), "east"); err == nil {
		t.Fatal("resolver error should fail")
	}
}

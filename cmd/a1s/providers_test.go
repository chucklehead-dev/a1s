package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	appruntime "github.com/chucklehead-dev/a1s/internal/runtime"
)

// TestProviders_RouteToInjected verifies each model loader resolver dispatches to
// the injected provider when one is set — the seam that makes hermetic
// integration tests possible. The nil-fallback (production) path is covered by
// every other test, which uses newModel and hits the awsSession accessors.
func TestProviders_RouteToInjected(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fa := &fakeAccountLister{}
	fr := &fakeRegionLister{}
	ft := &fakeTypeLister{}
	frl := &fakeResourceLister{}
	fs := &fakeSchemaDescriber{}
	fm := &fakeResourceMutator{}
	fw := &fakeMutationWaiter{}
	fg := newFakeGetter()

	m := newModelWithProviders(st, config.Config{}, config.Creds{}, providers{
		accounts:  func(*contexts.SSOClient) accountLister { return fa },
		regions:   func(contexts.CredentialResolution) regionLister { return fr },
		types:     func(*awsSession) typeLister { return ft },
		resources: func(*awsSession) resourceLister { return frl },
		schema:    func(*awsSession) schemaDescriber { return fs },
		mutator:   func(*awsSession) resourceMutator { return fm },
		waiter:    func(*awsSession) mutationWaiter { return fw },
		detail:    func(*awsSession) fetch.DetailGetter { return fg },
	})

	if m.accountLister(&contexts.SSOClient{}) != accountLister(fa) {
		t.Error("accountLister did not route to the injected provider")
	}
	if m.regionListerForCredential(contexts.CredentialResolution{}) != regionLister(fr) {
		t.Error("regionListerForCredential did not route to the injected provider")
	}
	if m.typeLister() != typeLister(ft) {
		t.Error("typeLister did not route to the injected provider")
	}
	if m.resourceLister() != resourceLister(frl) {
		t.Error("resourceLister did not route to the injected provider")
	}
	if m.schemaDescriber() != schemaDescriber(fs) {
		t.Error("schemaDescriber did not route to the injected provider")
	}
	if m.mutator() != resourceMutator(fm) {
		t.Error("mutator did not route to the injected provider")
	}
	if m.mutationWaiter() != mutationWaiter(fw) {
		t.Error("mutationWaiter did not route to the injected provider")
	}
	if m.detailGetter() != fetch.DetailGetter(fg) {
		t.Error("detailGetter did not route to the injected provider")
	}
}

func TestRuntimeConstructionWithFakeProviders(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	frl := &fakeResourceLister{}
	rt := appruntime.New(st, completeConfig(), validCreds(), appruntime.CacheOptions{
		Dependencies: appruntime.Dependencies{
			ModelProviders: providers{
				resources: func(*awsSession) resourceLister { return frl },
			},
		},
	})
	m := newModelWithRuntime(rt)

	if m.store != st {
		t.Fatal("model did not take store from runtime")
	}
	if m.fetch != rt.Fetcher {
		t.Fatal("model did not take fetcher from runtime")
	}
	if m.resourceLister() != resourceLister(frl) {
		t.Fatal("runtime-constructed model did not route to fake resource provider")
	}
}

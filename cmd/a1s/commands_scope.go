package main

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

// Scope discovery commands: credential region listing and per-scope resource
// type listing.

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

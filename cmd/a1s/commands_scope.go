package main

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

// Scope discovery commands: credential region listing and per-scope resource
// type listing.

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

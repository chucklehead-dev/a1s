package main

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// Resource read-path commands: list pages, detail fetches, and schema/type
// description loads.

// ---- resource list & detail ------------------------------------------------

// loadResourcesForScopeCmd fetches a single page for a single-scope browse.
func loadResourcesForScopeCmd(lister resourceLister, gen int, typeName string, scope browseScope, nextToken *string, pageSize int) tea.Cmd {
	return loadResourcesForTargetScopeCmd(lister, gen, typeName, scope, scope, nextToken, pageSize)
}

// loadResourcesForTargetScopeCmd fetches a single page of ListResources for the
// current type, continuing from nextToken. pageSize sets MaxResults so pages map
// to the UI's prefetch/fan-out unit. The stamp (gen + typeName + targetScope)
// attributes the page to the active browse target, while rowScope identifies the
// RegionScope that owns every returned row.
func loadResourcesForTargetScopeCmd(lister resourceLister, gen int, typeName string, targetScope, rowScope browseScope, nextToken *string, pageSize int) tea.Cmd {
	if pageSize <= 0 {
		pageSize = 25
	}
	stamp := browseStamp{Gen: gen, TypeName: typeName, Scope: targetScope}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		page, err := lister.ListResources(ctx, typeName, nextToken, pageSize)
		if err != nil {
			return resourcesPageErrMsg{stamp: stamp, rowScope: rowScope, err: err}
		}
		return resourcesPageMsg{
			stamp:     stamp,
			ids:       page.IDs,
			props:     page.Props,
			nextToken: page.NextToken,
			rowScope:  rowScope,
		}
	}
}

func loadResourceDetailForRefCmd(getter fetch.DetailGetter, gen int, typeName string, ref resourceRef) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		raw, err := getter.GetDetail(ctx, typeName, ref.Identifier)
		return resourceDetailReadyMsg{
			stamp:      browseStamp{Gen: gen, TypeName: typeName},
			scope:      ref.Scope,
			identifier: ref.Identifier,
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

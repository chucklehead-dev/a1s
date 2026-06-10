package browse

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// CallTimeout bounds every single AWS call the browse loaders issue.
const CallTimeout = 30 * time.Second

// Resource read-path commands: list pages, detail fetches, and schema/type
// description loads. Each captures its Stamp at construction (on the Update
// goroutine) and never reads model state from the command goroutine.

// LoadPage fetches a single page for a single-scope browse.
func LoadPage(lister awsclient.ResourceLister, gen int, typeName string, scope Scope, nextToken *string, pageSize int) tea.Cmd {
	return LoadPageForTarget(lister, gen, typeName, scope, scope, nextToken, pageSize)
}

// LoadPageForTarget fetches a single page of ListResources for the current
// type, continuing from nextToken. pageSize sets MaxResults so pages map to
// the UI's prefetch/fan-out unit. The stamp (gen + typeName + targetScope)
// attributes the page to the active browse target, while rowScope identifies
// the RegionScope that owns every returned row.
func LoadPageForTarget(lister awsclient.ResourceLister, gen int, typeName string, targetScope, rowScope Scope, nextToken *string, pageSize int) tea.Cmd {
	if pageSize <= 0 {
		pageSize = 25
	}
	stamp := Stamp{Gen: gen, TypeName: typeName, Scope: targetScope}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		page, err := lister.ListResources(ctx, typeName, nextToken, pageSize)
		if err != nil {
			return PageErrMsg{Stamp: stamp, RowScope: rowScope, Err: err}
		}
		return PageMsg{
			Stamp:     stamp,
			IDs:       page.IDs,
			Props:     page.Props,
			NextToken: page.NextToken,
			RowScope:  rowScope,
		}
	}
}

// LoadDetail fetches one resource's detail directly (outside the fetcher's
// streamed worker pool).
func LoadDetail(getter fetch.DetailGetter, gen int, typeName string, ref Ref) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		raw, err := getter.GetDetail(ctx, typeName, ref.Identifier)
		return DetailReadyMsg{
			Stamp:      Stamp{Gen: gen, TypeName: typeName},
			Scope:      ref.Scope,
			Identifier: ref.Identifier,
			JSON:       raw,
			Err:        err,
		}
	}
}

// FetchTypeInfo resolves a type's description (schema + provisioning type)
// through the persistent type cache: a fresh cache hit is returned without any
// network call; on a miss it calls DescribeType (via the describer) and writes
// the result back to the cache (best-effort — a cache write failure never
// fails the fetch). The cache is global (keyed by type name), so this is
// region-agnostic. A nil cache degrades to a plain describer call.
func FetchTypeInfo(ctx context.Context, cache *typecache.Cache, describer awsclient.SchemaDescriber, typeName string) (typecache.Description, error) {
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

// LoadSchemaColumns fetches the CloudFormation schema for a resource type
// (through the persistent type cache) and parses its top-level property names
// into selectable column candidates. A failure or an empty/unparseable schema
// yields Columns=nil, signalling the caller to fall back to property names
// observed in already-fetched resource details.
func LoadSchemaColumns(describer awsclient.SchemaDescriber, cache *typecache.Cache, typeName, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		desc, err := FetchTypeInfo(ctx, cache, describer, typeName)
		if err != nil {
			// Treated as non-fatal: surface as a fallback signal, not an error.
			return SchemaColumnsMsg{TypeName: typeName, ScopeKey: scopeKey, Columns: nil}
		}
		return SchemaColumnsMsg{TypeName: typeName, ScopeKey: scopeKey, Columns: props.ParseSchemaProperties(desc.Schema)}
	}
}

// DetailResultToMsg maps a streamed fetch.FetchResult onto DetailReadyMsg. It
// is the single mapping shared by WaitForDetail (the production waiter) and
// test drain helpers, so a new FetchResult field can't silently fail to
// propagate to one of two hand-copied conversions.
func DetailResultToMsg(r fetch.FetchResult) DetailReadyMsg {
	return DetailReadyMsg{
		Stamp:      Stamp{Gen: r.Gen, TypeName: r.TypeName},
		Scope:      ScopeFromCacheKey(r.Scope),
		Identifier: r.Identifier,
		JSON:       r.JSON,
		Err:        r.Err,
	}
}

// WaitForDetail blocks on the next streamed result and delivers it as a
// DetailReadyMsg. The root Update re-arms it on each delivery so one waiter is
// always pending (the examples/realtime pattern).
func WaitForDetail(out <-chan fetch.FetchResult) tea.Cmd {
	return func() tea.Msg {
		return DetailResultToMsg(<-out)
	}
}

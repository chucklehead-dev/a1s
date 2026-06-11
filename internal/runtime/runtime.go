// Package runtime owns process-level dependencies that the TUI model consumes:
// persisted stores, caches, fetcher construction, and debug hooks.
package runtime

import (
	"time"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/prefetchstate"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

type FetchPanicHook func(id string, v any, stack []byte)

type Runtime struct {
	Store         *config.Store
	Config        config.Config
	Creds         config.Creds
	FetchConfig   fetch.Config
	Fetcher       *fetch.Fetcher
	TypeStore     *typecache.Cache
	ScopeStore    *scopecache.Cache
	PrefetchState *prefetchstate.Store
	Dependencies  Dependencies
	// ReadOnly is the session's resolved read-only mode. New seeds it from the
	// persisted config; main.go overwrites it when --readonly was set on the
	// command line (the flag wins). It lives here rather than only on Config so
	// a flag-forced session never persists readOnly back into config.yaml.
	ReadOnly bool
}

type Dependencies struct {
	// ModelProviders carries an opaque provider bundle for the command package.
	// internal/runtime cannot depend on cmd/a1s types, so the model unwraps this
	// only when it recognizes the concrete provider bundle it owns.
	ModelProviders any
}

type CacheOptions struct {
	DirOverride    string
	TypeTTL        time.Duration
	ScopeTTL       time.Duration
	Warnf          func(format string, args ...any)
	FetchPanicHook FetchPanicHook
	Dependencies   Dependencies
}

func New(st *config.Store, cfg config.Config, creds config.Creds, opts CacheOptions) *Runtime {
	rt := &Runtime{
		Store:        st,
		Config:       cfg,
		Creds:        creds,
		FetchConfig:  cfg.FetchConfig(),
		Dependencies: opts.Dependencies,
		ReadOnly:     cfg.ReadOnly,
	}
	rt.Fetcher = fetch.New(rt.FetchConfig)
	if opts.FetchPanicHook != nil {
		rt.Fetcher.SetOnPanic(opts.FetchPanicHook)
	}
	rt.openCaches(opts)
	return rt
}

func (rt *Runtime) openCaches(opts CacheOptions) {
	if opts.DirOverride == "" && opts.TypeTTL == 0 && opts.ScopeTTL == 0 {
		return
	}
	warnf := opts.Warnf
	if warnf == nil {
		warnf = func(string, ...any) {}
	}
	cacheBase, err := typecache.Dir(opts.DirOverride)
	if err != nil {
		warnf("caches disabled: %v", err)
		return
	}
	if tc, err := typecache.Open(cacheBase, opts.TypeTTL); err != nil {
		warnf("type cache disabled: %v", err)
	} else {
		rt.TypeStore = tc
	}
	if sc, err := scopecache.Open(cacheBase, opts.ScopeTTL); err != nil {
		warnf("scope cache disabled: %v", err)
	} else {
		rt.ScopeStore = sc
	}
	if ps, err := prefetchstate.Open(cacheBase); err != nil {
		warnf("prefetch state disabled: %v", err)
	} else {
		rt.PrefetchState = ps
	}
}

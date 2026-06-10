package browse

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/prefetchstate"
)

// Component bundles the browse cluster's state, embedded once in the root
// model. The screens migrate in here slice by slice (detail, filter, list,
// columns); until then it carries the Session alone.
type Component struct {
	Session Session
	List    ListScreen
	Detail  DetailScreen
	Filter  FilterScreen
	Columns ColumnPicker
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Fetch    *fetch.Fetcher
	FetchCfg fetch.Config
	Prefetch *prefetchstate.Store
	Keys     keys.Map
	Styles   theme.Styles
}

func New(o Options) Component {
	return Component{
		List:    NewListScreen(),
		Detail:  NewDetailScreen(),
		Filter:  NewFilterScreen(),
		Columns: NewColumnPicker(),
		Session: Session{
			Fetch:      o.Fetch,
			FetchCfg:   o.FetchCfg,
			Prefetch:   o.Prefetch,
			Keys:       o.Keys,
			Styles:     o.Styles,
			SchemaCols: make(map[string][]string),
			ListCache:  make(map[string]*ListCacheEntry),
		},
	}
}

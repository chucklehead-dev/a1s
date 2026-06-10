package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

// The browse read-path loaders live in internal/app/browse. These aliases keep
// call sites short while the cluster migrates.
var (
	loadResourcesForScopeCmd       = browse.LoadPage
	loadResourcesForTargetScopeCmd = browse.LoadPageForTarget
	loadResourceDetailForRefCmd    = browse.LoadDetail
	loadResourceSchemaCmd          = browse.LoadSchemaColumns
)

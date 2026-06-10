package main

import (
	"charm.land/bubbles/v2/list"
)

// errMsg surfaces a non-fatal error in the status bar.
type errMsg struct {
	err error
}

func (e errMsg) Error() string { return e.err.Error() }

// resourceTypesLoadedMsg delivers resource-type list items for a scope. scopeKey
// is the current browse-scope cache key and is used to populate the session type
// cache.
type resourceTypesLoadedMsg struct {
	scopeKey string
	items    []list.Item
}

// ---- resource creation & update ---------------------------------------------

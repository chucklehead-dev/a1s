package main

import (
	"strings"

	"charm.land/bubbles/v2/list"
)

// List item adapters shared by the scope/type pickers.

// ---- list item types -------------------------------------------------------

// resourceTypeItem is a selectable CloudFormation resource type name.
type resourceTypeItem struct {
	typeName string
	aliases  []string
}

func (i resourceTypeItem) Title() string       { return i.typeName }
func (i resourceTypeItem) Description() string { return strings.Join(i.aliases, ", ") }
func (i resourceTypeItem) FilterValue() string {
	if len(i.aliases) == 0 {
		return i.typeName
	}
	return i.typeName + " " + strings.Join(i.aliases, " ")
}

func typeItemNames(items []list.Item) []string {
	names := make([]string, 0, len(items))
	for _, it := range items {
		if t, ok := it.(resourceTypeItem); ok {
			names = append(names, t.typeName)
		}
	}
	return names
}

func typeItemsFromNames(names []string) []list.Item {
	items := make([]list.Item, 0, len(names))
	for _, n := range names {
		items = append(items, resourceTypeItem{typeName: n})
	}
	return items
}

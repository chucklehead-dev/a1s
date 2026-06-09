package main

import (
	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/props"
)

type resourceDetailLookup func(identifier string) (raw string, ok bool)

// buildResourceTable derives the table's columns and rows from resource-list
// data. Detail cache values win over ListResources properties when available.
func buildResourceTable(width int, ids, listProps, cols []string, lookup resourceDetailLookup) ([]table.Column, []table.Row) {
	rows := make([]table.Row, 0, len(ids))
	for i, id := range ids {
		raw := ""
		if i < len(listProps) {
			raw = listProps[i]
		}
		rows = append(rows, buildResourceRow(id, raw, cols, lookup))
	}
	return buildResourceColumns(width, cols, ids...), rows
}

func buildResourceRow(id, listRaw string, cols []string, lookup resourceDetailLookup) table.Row {
	raw := listRaw
	if lookup != nil {
		if detail, ok := lookup(id); ok {
			raw = detail
		}
	}
	vals := props.ParsePropsKeys(&raw, cols)
	row := make(table.Row, 0, len(cols)+1)
	row = append(row, id)
	for _, k := range cols {
		row = append(row, vals[k])
	}
	return row
}

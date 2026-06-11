package browse

import "strings"

// Tag columns: a selected column spelled "tag:Key" renders the value of tag
// Key, read from the resource's Tags property in the best available raw JSON
// (detail when cached, else the ListResources row). Both CloudFormation tag
// shapes are handled by props.TagValues. Like ARN, tag cells are sparse
// until detail lands, so a selected tag column makes the type
// detail-prefetch-eligible (PrefetchNeeded). The syntax is valid both
// hand-written in the views: config and through the column picker's `t`
// form.

// TagColumnPrefix spells a tag column ("tag:Key").
const TagColumnPrefix = "tag:"

// IsTagColumn reports whether column is a tag column (a non-empty key after
// the prefix).
func IsTagColumn(column string) bool {
	return len(column) > len(TagColumnPrefix) && strings.HasPrefix(column, TagColumnPrefix)
}

// TagColumnKey is the tag key a tag column addresses ("tag:Team" -> "Team").
func TagColumnKey(column string) string {
	return strings.TrimPrefix(column, TagColumnPrefix)
}

// TagColumnName spells the column for a tag key ("Team" -> "tag:Team").
func TagColumnName(key string) string {
	return TagColumnPrefix + key
}

// plainPropertyColumns filters cols down to plain resource property names —
// synthetic origin metadata AND tag columns removed — the key set
// ParsePropsKeys should actually look up in Properties JSON.
func plainPropertyColumns(cols []string) []string {
	out := make([]string, 0, len(cols))
	for _, col := range PropertyColumns(cols) {
		if IsTagColumn(col) {
			continue
		}
		out = append(out, col)
	}
	return out
}

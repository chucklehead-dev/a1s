package main

import "github.com/chucklehead-dev/a1s/internal/tui/selection"

func markedOrCursorSelection[K comparable](keys []K, marks *selection.Model[K], cursor int, selectable func(int, K) bool) []K {
	if marks != nil && marks.Count() > 0 {
		selected := make([]K, 0, marks.Count())
		for i, key := range keys {
			if !marks.Marked(key) {
				continue
			}
			if selectable != nil && !selectable(i, key) {
				continue
			}
			selected = append(selected, key)
		}
		return selected
	}
	if cursor < 0 || cursor >= len(keys) {
		return nil
	}
	key := keys[cursor]
	if selectable != nil && !selectable(cursor, key) {
		return nil
	}
	return []K{key}
}

// Package selection tracks generic marked-row state for ordered key sets:
// toggle, range-mark, and clear, with selectability predicates supplied by
// the caller. Contract: docs/components/selection.md.
package selection

// Model tracks marked rows for an ordered key set. It owns only selection
// state; callers own row data, rendering, and side effects.
type Model[K comparable] struct {
	marks map[K]struct{}
}

// New returns an empty selection model.
func New[K comparable]() Model[K] {
	return Model[K]{marks: make(map[K]struct{})}
}

// Count returns the number of marked keys.
func (m *Model[K]) Count() int {
	return len(m.marks)
}

// Marked reports whether key is marked.
func (m *Model[K]) Marked(key K) bool {
	_, ok := m.marks[key]
	return ok
}

// Marks returns a copy of the current mark set.
func (m *Model[K]) Marks() map[K]struct{} {
	out := make(map[K]struct{}, len(m.marks))
	for key := range m.marks {
		out[key] = struct{}{}
	}
	return out
}

// SetMarks replaces the current mark set with a copy of marks.
func (m *Model[K]) SetMarks(marks map[K]struct{}) {
	m.marks = make(map[K]struct{}, len(marks))
	for key := range marks {
		m.marks[key] = struct{}{}
	}
}

// Clear removes all marks and reports whether state changed.
func (m *Model[K]) Clear() bool {
	if len(m.marks) == 0 {
		return false
	}
	m.marks = make(map[K]struct{})
	return true
}

// Toggle toggles the key at cursor and reports whether state changed.
func (m *Model[K]) Toggle(keys []K, cursor int, selectable func(int, K) bool) bool {
	if cursor < 0 || cursor >= len(keys) {
		return false
	}
	key := keys[cursor]
	if selectable != nil && !selectable(cursor, key) {
		return false
	}
	if m.marks == nil {
		m.marks = make(map[K]struct{})
	}
	if _, ok := m.marks[key]; ok {
		delete(m.marks, key)
		return true
	}
	m.marks[key] = struct{}{}
	return true
}

// MarkRange marks every selectable row from the nearest marked row to cursor.
// If nothing is marked, it behaves like Toggle.
func (m *Model[K]) MarkRange(keys []K, cursor int, selectable func(int, K) bool) bool {
	if cursor < 0 || cursor >= len(keys) {
		return false
	}
	if len(m.marks) == 0 {
		return m.Toggle(keys, cursor, selectable)
	}
	anchor := m.Nearest(keys, cursor)
	if anchor < 0 {
		return m.Toggle(keys, cursor, selectable)
	}
	start, end := anchor, cursor
	if start > end {
		start, end = end, start
	}
	if m.marks == nil {
		m.marks = make(map[K]struct{})
	}
	changed := false
	for i := start; i <= end; i++ {
		key := keys[i]
		if selectable != nil && !selectable(i, key) {
			continue
		}
		if _, ok := m.marks[key]; ok {
			continue
		}
		m.marks[key] = struct{}{}
		changed = true
	}
	return changed
}

// Nearest returns the index of the marked row nearest cursor. Ties choose the
// lower row index to match the app's existing range-mark behavior.
func (m *Model[K]) Nearest(keys []K, cursor int) int {
	best := -1
	bestDist := len(keys) + 1
	for i, key := range keys {
		if _, ok := m.marks[key]; !ok {
			continue
		}
		dist := i - cursor
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist || (dist == bestDist && (best < 0 || i < best)) {
			best = i
			bestDist = dist
		}
	}
	return best
}

// Ordered returns marked keys in row order.
func (m *Model[K]) Ordered(keys []K) []K {
	out := make([]K, 0, len(m.marks))
	for _, key := range keys {
		if _, ok := m.marks[key]; ok {
			out = append(out, key)
		}
	}
	return out
}

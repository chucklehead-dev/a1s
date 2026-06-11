package streams

import (
	"context"
	"strconv"
	"strings"
)

// CompositeSource reads several sources as one stream: a group scope's
// scope-wide change view fetches each member region's trail in turn. The
// cursor encodes "(source index)|(sub-cursor)" so the window pages through
// source 0 completely, then source 1, and so on; the pane's oldest-first
// merge interleaves the results by timestamp regardless of read order.
// Poll-only, like its trail members.
type CompositeSource struct {
	Sources []Source
}

func (s CompositeSource) CanFollow() bool { return false }

func (s CompositeSource) Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	if len(s.Sources) == 0 {
		return nil, nil, nil
	}
	idx, sub, ok := decodeCompositeCursor(cursor)
	if !ok || idx >= len(s.Sources) {
		idx, sub = 0, nil
	}
	events, next, err := s.Sources[idx].Fetch(ctx, window, sub)
	if err != nil {
		return nil, nil, err
	}
	if next != nil {
		return events, encodeCompositeCursor(idx, next), nil
	}
	if idx+1 < len(s.Sources) {
		return events, encodeCompositeCursor(idx+1, nil), nil
	}
	return events, nil, nil
}

func encodeCompositeCursor(idx int, sub Cursor) Cursor {
	token := strconv.Itoa(idx) + "|"
	if sub != nil {
		token += *sub
	}
	return Cursor(&token)
}

func decodeCompositeCursor(cursor Cursor) (int, Cursor, bool) {
	if cursor == nil {
		return 0, nil, true
	}
	head, rest, found := strings.Cut(*cursor, "|")
	if !found {
		return 0, nil, false
	}
	idx, err := strconv.Atoi(head)
	if err != nil || idx < 0 {
		return 0, nil, false
	}
	if rest == "" {
		return idx, nil, true
	}
	return idx, Cursor(&rest), true
}

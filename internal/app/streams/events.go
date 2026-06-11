// Package streams owns the reusable event-stream surface: one stream
// abstraction (Source) with two implementations — CloudWatch Logs over
// FilterLogEvents (followable) and CloudTrail event history over
// LookupEvents (poll-only, 2 TPS rate-keyed) — plus the pane screen that
// renders them and the scope change watch. It follows the cluster carve
// conventions: AWS reads go through internal/awsclient listers, async
// results are stale-guarded by pane/watch generation, and app effects cross
// a small compile-asserted Host facade.
package streams

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Kind labels which source produced an event.
type Kind int

const (
	KindLogs Kind = iota
	KindTrail
)

func (k Kind) String() string {
	if k == KindTrail {
		return "history"
	}
	return "logs"
}

// EventResource is one resource reference attached to a CloudTrail event,
// carried as a typed field (not just raw JSON) so a follow-up row matcher
// can correlate events against loaded resource rows.
type EventResource struct {
	Type string
	Name string
}

// StreamEvent is one time-ordered event row, source-agnostic. Detail holds
// the raw document for the peek view (the CloudTrailEvent JSON, or the full
// log message); Summary is the table cell (event name / message head).
type StreamEvent struct {
	ID        string // source event id, for deduplication across polls
	Timestamp time.Time
	Kind      Kind
	Actor     string // CloudTrail username/identity; empty for logs
	Summary   string
	Detail    string
	Resources []EventResource // CloudTrail Resources[]; nil for logs
}

// Window is one bounded time range. End is exclusive enough for both wire
// contracts (the sources map it onto each API's own boundary semantics).
type Window struct {
	Start, End time.Time
}

// WindowEnding builds the window covering the d duration up to end.
func WindowEnding(end time.Time, d time.Duration) Window {
	return Window{Start: end.Add(-d), End: end}
}

// Cursor continues a window read; nil is the window start. Fetch returns a
// nil next cursor once the window is fully read.
type Cursor *string

// Source is the one stream abstraction: a window-bounded, cursor-paged
// event read. CanFollow reports whether the source supports live tailing
// (repeated forward polls); CloudTrail event history does not.
type Source interface {
	Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error)
	CanFollow() bool
}

// WindowPresets are the selectable time ranges, narrowest first. The pane's
// range keys step through them.
var WindowPresets = []time.Duration{
	15 * time.Minute,
	time.Hour,
	6 * time.Hour,
	24 * time.Hour,
	7 * 24 * time.Hour,
}

// Default preset indexes per source: logs open narrow (recent activity),
// trail history opens at a day (management events are sparse).
const (
	DefaultLogsPreset  = 1 // 1h
	DefaultTrailPreset = 3 // 24h
)

// ClampPreset bounds a preset index into WindowPresets.
func ClampPreset(i int) int {
	if i < 0 {
		return 0
	}
	if i >= len(WindowPresets) {
		return len(WindowPresets) - 1
	}
	return i
}

// PresetLabel renders a preset duration for the pane header (15m, 1h, 24h, 7d).
func PresetLabel(d time.Duration) string {
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return itoa(int(d/(24*time.Hour))) + "d"
	case d >= time.Hour && d%time.Hour == 0:
		return itoa(int(d/time.Hour)) + "h"
	default:
		return itoa(int(d/time.Minute)) + "m"
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// MergeEvents folds batch into events: existing IDs are skipped (a re-poll
// overlaps its predecessor window), the result is sorted oldest-first with a
// stable tie-break on ID so renders are deterministic.
func MergeEvents(events, batch []StreamEvent) []StreamEvent {
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		if e.ID != "" {
			seen[e.ID] = true
		}
	}
	for _, e := range batch {
		if e.ID != "" && seen[e.ID] {
			continue
		}
		if e.ID != "" {
			seen[e.ID] = true
		}
		events = append(events, e)
	}
	slices.SortStableFunc(events, func(a, b StreamEvent) int {
		if c := a.Timestamp.Compare(b.Timestamp); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return events
}

// SummaryHead is the first line of a message, for the Summary column.
func SummaryHead(message string) string {
	if i := strings.IndexByte(message, '\n'); i >= 0 {
		return message[:i]
	}
	return message
}

// Follow-poll backoff: the base interval doubles while polls come back
// empty and snaps back to base when new events arrive.
const (
	FollowBaseDelay = 2 * time.Second
	FollowMaxDelay  = 30 * time.Second
)

// NextFollowDelay computes the next follow-poll delay from the previous one.
func NextFollowDelay(prev time.Duration, gotNew bool) time.Duration {
	if gotNew || prev <= 0 {
		return FollowBaseDelay
	}
	next := prev * 2
	if next > FollowMaxDelay {
		return FollowMaxDelay
	}
	return next
}

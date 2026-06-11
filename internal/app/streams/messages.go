package streams

// Async result messages for the event-stream pane. Every message carries the
// pane generation; handlers drop mismatches (the stale-guard recipe in
// docs/ARCHITECTURE.md — the pane's discriminator is its own Gen, bumped on
// every open/refresh/close, because the pane outlives no browse transitions:
// closing it always bumps).

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// EventsMsg delivers one fetched page of stream events. Cursor non-nil means
// the window has more pages (the handler chains the next fetch). Follow
// marks a forward follow-poll result; Window is the range that was read so
// the handler can advance the pane's window end.
type EventsMsg struct {
	Gen    int
	Events []StreamEvent
	Cursor Cursor
	Window Window
	Follow bool
	Err    error
}

// FollowTickMsg re-arms the follow poll for generation Gen.
type FollowTickMsg struct {
	Gen int
}

// TailStartedMsg delivers a freshly dialed live tail session, or the dial
// failure (which falls back to polling follow).
type TailStartedMsg struct {
	Gen     int
	Session awsclient.LiveTailSession
	Err     error
}

// TailEventsMsg delivers one live-tail batch. Closed marks normal stream
// end; Err a terminal stream failure. Either way the session is finished.
type TailEventsMsg struct {
	Gen    int
	Events []StreamEvent
	Err    error
	Closed bool
}

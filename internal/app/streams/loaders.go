package streams

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds every single AWS call the stream loaders issue.
const CallTimeout = 30 * time.Second

func contextWithCallTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), CallTimeout)
}

// LoadEvents fetches one page of src's events for window, continuing from
// cursor. The gen is captured at construction on the Update goroutine.
func LoadEvents(src Source, gen int, window Window, cursor Cursor, follow bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		events, next, err := src.Fetch(ctx, window, cursor)
		return EventsMsg{
			Gen:    gen,
			Events: events,
			Cursor: next,
			Window: window,
			Follow: follow,
			Err:    err,
		}
	}
}

// FollowTick schedules the next follow poll after delay.
func FollowTick(gen int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return FollowTickMsg{Gen: gen}
	})
}

// StartTail dials a live tail stream for the pane generation.
func StartTail(opener TailOpener, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		session, err := opener.OpenTail(ctx)
		return TailStartedMsg{Gen: gen, Session: session, Err: err}
	}
}

// WaitForTail blocks on the next live-tail delivery; the handler re-arms it
// after every batch (the examples/realtime pattern).
func WaitForTail(session awsclient.LiveTailSession, gen int) tea.Cmd {
	return func() tea.Msg {
		batch, ok := <-session.Events()
		if !ok {
			return TailEventsMsg{Gen: gen, Closed: true}
		}
		return TailEventsMsg{Gen: gen, Events: LogEventsToStream(batch.Events), Err: batch.Err}
	}
}

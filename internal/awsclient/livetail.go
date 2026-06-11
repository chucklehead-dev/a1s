package awsclient

// CloudWatch Logs StartLiveTail bridge: the SDK's streaming event channel is
// pumped into a plain LiveTailBatch channel the UI layer can drain with a
// re-arming tea.Cmd (the examples/realtime pattern). The pump is a raw
// goroutine started outside Bubble Tea, so it carries its own panic recovery
// per docs/ARCHITECTURE.md.

import (
	"context"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cwltypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

// LiveTailBatch is one delivery from a live tail session: new log events, or
// the terminal error that ended the stream.
type LiveTailBatch struct {
	Events []LogEvent
	Err    error
}

// LiveTailSession is one open live tail stream. Events is closed when the
// stream ends (after delivering a final Err batch when it ended abnormally).
// Close is idempotent and must be called when the UI is done with the
// session (pane close, follow off, refresh).
type LiveTailSession interface {
	Events() <-chan LiveTailBatch
	Close()
}

// LiveTailStarter opens a live tail stream over one log group with an
// optional server-side filter pattern.
type LiveTailStarter interface {
	StartLiveTail(ctx context.Context, logGroup, pattern string) (LiveTailSession, error)
}

// CWLLiveTailStarter is the production LiveTailStarter. StartLiveTail wants
// log group ARNs, so the starter carries the region/account to derive one
// from the group name.
type CWLLiveTailStarter struct {
	Logs      *cloudwatchlogs.Client
	Region    string
	AccountID string
}

func (s CWLLiveTailStarter) StartLiveTail(ctx context.Context, logGroup, pattern string) (LiveTailSession, error) {
	if s.Region == "" || s.AccountID == "" {
		return nil, fmt.Errorf("live tail needs a resolved region and account to address log group %q", logGroup)
	}
	arn := fmt.Sprintf("arn:aws:logs:%s:%s:log-group:%s", s.Region, s.AccountID, logGroup)
	input := &cloudwatchlogs.StartLiveTailInput{LogGroupIdentifiers: []string{arn}}
	if pattern != "" {
		input.LogEventFilterPattern = &pattern
	}
	// The session outlives the starting call: derive its lifetime from a
	// fresh cancelable context owned by Close, not the caller's ctx.
	streamCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	out, err := s.Logs.StartLiveTail(streamCtx, input)
	if err != nil {
		cancel()
		return nil, err
	}
	session := &cwlLiveTailSession{
		stream: out.GetStream(),
		cancel: cancel,
		out:    make(chan LiveTailBatch, 4),
	}
	go session.pump()
	return session, nil
}

type cwlLiveTailSession struct {
	stream *cloudwatchlogs.StartLiveTailEventStream
	cancel context.CancelFunc
	out    chan LiveTailBatch
}

func (s *cwlLiveTailSession) Events() <-chan LiveTailBatch { return s.out }

func (s *cwlLiveTailSession) Close() {
	s.cancel()
	_ = s.stream.Close()
}

// pump drains the SDK event stream into the batch channel until the stream
// ends. Raw goroutine: recover panics into a terminal error batch.
func (s *cwlLiveTailSession) pump() {
	defer close(s.out)
	defer func() {
		if v := recover(); v != nil {
			s.out <- LiveTailBatch{Err: fmt.Errorf("live tail pump panic: %v\n%s", v, debug.Stack())}
		}
	}()
	for event := range s.stream.Events() {
		update, ok := event.(*cwltypes.StartLiveTailResponseStreamMemberSessionUpdate)
		if !ok {
			continue // SessionStart and unknown members carry no log events
		}
		batch := make([]LogEvent, 0, len(update.Value.SessionResults))
		for _, e := range update.Value.SessionResults {
			batch = append(batch, LogEvent{
				Timestamp: time.UnixMilli(aws.ToInt64(e.Timestamp)).UTC(),
				Stream:    aws.ToString(e.LogStreamName),
				Message:   aws.ToString(e.Message),
			})
		}
		if len(batch) == 0 {
			continue
		}
		s.out <- LiveTailBatch{Events: batch}
	}
	if err := s.stream.Err(); err != nil {
		s.out <- LiveTailBatch{Err: err}
	}
}

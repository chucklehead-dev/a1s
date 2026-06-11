package sns

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// AttrsTimeout bounds the GetTopicAttributes call.
const AttrsTimeout = 10 * time.Second

// PublishTimeout bounds the sns:Publish call.
const PublishTimeout = 15 * time.Second

// FetchAttrsCmd fetches the topic's attributes so the confirm step can show
// the approximate subscriber count.
func FetchAttrsCmd(attributer awsclient.SNSTopicAttributer, gen int, topicARN string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), AttrsTimeout)
		defer cancel()
		attrs, err := attributer.GetTopicAttributes(ctx, topicARN)
		return AttrsFetchedMsg{Gen: gen, Attrs: attrs, Err: err}
	}
}

// PublishCmd issues sns:Publish with the given parameters.
func PublishCmd(publisher awsclient.SNSPublisher, gen int, topicARN, message, subject, messageGroupID, deduplicationID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), PublishTimeout)
		defer cancel()
		msgID, err := publisher.Publish(ctx, topicARN, message, subject, messageGroupID, deduplicationID)
		return PublishResultMsg{Gen: gen, MessageID: msgID, Err: err}
	}
}

// EditorCmd suspends the TUI and opens path in $EDITOR via tea.ExecProcess,
// returning EditorClosedMsg when the editor exits. Mirrors invoke.EditorCmd.
func EditorCmd(path string) tea.Cmd {
	return tea.ExecProcess(editbuf.Command(path), func(err error) tea.Msg {
		return EditorClosedMsg{Path: path, Err: err}
	})
}

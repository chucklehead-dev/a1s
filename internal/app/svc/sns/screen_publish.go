package sns

// PublishScreen is the SNS publish surface. It drives a state machine through
// four phases:
//
//	PhaseForm    — collect publish parameters (Subject, MessageGroupId for FIFO)
//	PhaseEditor  — $EDITOR open for the message body
//	PhaseConfirm — show topic ARN, byte size, subscriber count; confirm y/n
//	PhasePublish — waiting on sns:Publish (spinner active)
//	PhaseResult  — show the published MessageId
//	PhaseFailed  — show an AWS-level error
//
// Stale guard: Gen is bumped on every open/close; async results carry Gen and
// are dropped on mismatch. The editor exit is matched by path (documented
// exception: the overlay may close before the ExecProcess is issued).

import (
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

// Phase is the publish surface's interaction step.
type Phase int

const (
	// PhaseForm: the parameter form (Subject, MessageGroupId for FIFO).
	PhaseForm Phase = iota
	// PhaseEditor: $EDITOR is open for the message body.
	PhaseEditor
	// PhaseConfirm: show topic ARN, byte size, subscriber count; y/n.
	PhaseConfirm
	// PhasePublish: sns:Publish is in flight (spinner active).
	PhasePublish
	// PhaseResult: the publish succeeded; shows the MessageId.
	PhaseResult
	// PhaseFailed: an AWS-level error occurred.
	PhaseFailed
)

// PublishScreen is the full SNS publish surface state. Embedded in Component.
type PublishScreen struct {
	Phase Phase
	// Gen is bumped on every open/close so stale async results are dropped.
	Gen int

	// Topic identity (set at open time from the resource row).
	TopicARN string
	IsFIFO   bool // detected from ARN suffix ".fifo"

	// Form state (PhaseForm).
	paramForm   form.Model
	subject     string // optional subject
	groupID     string // FIFO: required MessageGroupId
	dedupID     string // FIFO: optional MessageDeduplicationId
	formErr     string // inline validation error

	// Editor state (path-matched for stale-close detection).
	bodyPath string
	body     string // trimmed body from the editor

	// Confirm state: fetched topic attributes for the subscriber count.
	topicAttrs   awsclient.SNSTopicAttributes
	attrsFetched bool

	// Result state.
	messageID string // from PhaseResult
	failure   string // from PhaseFailed

	// Dimensions for view rendering.
	w, h int
}

// NewPublishScreen returns a zero-value PublishScreen.
func NewPublishScreen() PublishScreen {
	return PublishScreen{}
}

// SetSize propagates the container dimensions so PublishView can lay out.
func (s *PublishScreen) SetSize(w, h int) { s.w, s.h = w, h }

// Focused reports whether any text input in the parameter form is focused,
// so the shell can suppress global hotkeys while the operator is typing.
func (s *PublishScreen) Focused() bool {
	return s.Phase == PhaseForm && s.paramForm.AnyFocused()
}

// OpenPublish opens the publish surface for topicARN. It starts by showing
// the parameter form (PhaseForm), then moves to the editor (PhaseEditor) when
// the form is submitted.
func (c *Component) OpenPublish(h Host, topicARN string) tea.Cmd {
	s := &c.Publish
	s.Gen++
	s.Phase = PhaseForm
	s.TopicARN = topicARN
	s.IsFIFO = strings.HasSuffix(strings.ToLower(topicARN), ".fifo")
	s.subject = ""
	s.groupID = ""
	s.dedupID = ""
	s.formErr = ""
	s.bodyPath = ""
	s.body = ""
	s.attrsFetched = false
	s.topicAttrs = awsclient.SNSTopicAttributes{}
	s.messageID = ""
	s.failure = ""
	s.paramForm = buildParamForm(s.IsFIFO)
	h.SetStatus("")
	return nil
}

// ClosePublish tears down: bumps generation, clears spinner, removes temp
// file, closes overlay.
func (c *Component) ClosePublish(h Host) {
	s := &c.Publish
	s.Gen++
	s.Phase = PhaseForm
	if s.bodyPath != "" {
		removeSNSTemp(s.bodyPath)
		s.bodyPath = ""
	}
	s.body = ""
	h.SetBusy(false)
	h.CloseSNSOverlay()
}

// HandleAttrsFetched processes the topic attributes response. Gen-matched only;
// non-fatal on error (the confirm still shows, just without subscriber count).
func (c *Component) HandleAttrsFetched(h Host, msg AttrsFetchedMsg) tea.Cmd {
	s := &c.Publish
	if msg.Gen != s.Gen {
		return nil
	}
	s.attrsFetched = true
	if msg.Err == nil {
		s.topicAttrs = msg.Attrs
	}
	return nil
}

// HandlePublishResult processes the sns:Publish response.
func (c *Component) HandlePublishResult(h Host, msg PublishResultMsg) tea.Cmd {
	s := &c.Publish
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		s.failure = fmt.Sprintf("sns:Publish failed: %s", msg.Err.Error())
		s.Phase = PhaseFailed
		return nil
	}
	s.messageID = msg.MessageID
	s.Phase = PhaseResult
	h.SetStatus("SNS: published — MessageId: " + msg.MessageID)
	return nil
}

// HandleEditorClosed processes the editor exit for the message body. Stale
// closes (path mismatch) are dropped. On a valid close, advances to PhaseConfirm
// (fetching topic attributes in parallel).
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	s := &c.Publish
	if s.bodyPath == "" || msg.Path != s.bodyPath {
		return nil
	}
	if msg.Err != nil {
		h.SetStatus("SNS: editor failed — " + msg.Err.Error())
		c.ClosePublish(h)
		return nil
	}
	raw, err := os.ReadFile(msg.Path)
	if err != nil {
		h.SetStatus("SNS: could not read body file")
		c.ClosePublish(h)
		return nil
	}
	body := strings.TrimSpace(editbuf.StripErrorBlock(string(raw)))
	if body == "" {
		c.ClosePublish(h)
		h.SetStatus("SNS publish: cancelled (empty body)")
		return nil
	}
	s.body = body
	s.Phase = PhaseConfirm
	// Fetch topic attributes for the subscriber count in the confirm step.
	return FetchAttrsCmd(c.Session.Attributer, s.Gen, s.TopicARN)
}

// UpdatePublish routes key messages to the active phase.
func (c *Component) UpdatePublish(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Publish
	switch s.Phase {
	case PhaseForm:
		return c.updateForm(h, msg)
	case PhaseEditor:
		// Editor owns the terminal; keys arriving here are unusual but safe.
		if km, ok := msg.(tea.KeyPressMsg); ok && km.String() == "esc" {
			c.ClosePublish(h)
			h.SetStatus("SNS publish: cancelled")
		}
		return nil
	case PhaseConfirm:
		return c.updateConfirm(h, msg)
	case PhaseResult, PhaseFailed:
		return c.updateDone(h, msg)
	case PhasePublish:
		if km, ok := msg.(tea.KeyPressMsg); ok && km.String() == "esc" {
			c.ClosePublish(h)
			h.SetStatus("SNS publish: cancelled")
		}
		return nil
	}
	return nil
}

func (c *Component) updateForm(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Publish
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		switch m.String() {
		case "esc":
			c.ClosePublish(h)
			return nil
		case "tab", "shift+tab":
			delta := 1
			if m.String() == "shift+tab" {
				delta = -1
			}
			return s.paramForm.FocusNext(delta)
		case "enter":
			return c.submitForm(h)
		}
		return s.paramForm.Update(msg)
	}
	return s.paramForm.Update(msg)
}

func (c *Component) submitForm(h Host) tea.Cmd {
	s := &c.Publish
	s.formErr = ""

	s.subject = strings.TrimSpace(s.paramForm.Value("subject"))
	if s.IsFIFO {
		s.groupID = strings.TrimSpace(s.paramForm.Value("group_id"))
		if s.groupID == "" {
			s.formErr = "MessageGroupId is required for FIFO topics"
			return nil
		}
		s.dedupID = strings.TrimSpace(s.paramForm.Value("dedup_id"))
	}

	// Move to the editor phase: write a stub body to a temp file.
	stub := ""
	path, err := editbuf.WriteTempFile("sns-publish", stub)
	if err != nil {
		h.SetStatus("SNS: could not create body temp file: " + err.Error())
		c.ClosePublish(h)
		return nil
	}
	s.bodyPath = path
	s.Phase = PhaseEditor
	return EditorCmd(path)
}

func (c *Component) updateConfirm(h Host, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "y", "enter":
		return c.submitPublish(h)
	case "n", "esc":
		c.ClosePublish(h)
		h.SetStatus("SNS publish: cancelled")
	}
	return nil
}

func (c *Component) submitPublish(h Host) tea.Cmd {
	s := &c.Publish
	s.Phase = PhasePublish
	return tea.Batch(
		h.SetBusy(true),
		PublishCmd(c.Session.Publisher, s.Gen, s.TopicARN, s.body, s.subject, s.groupID, s.dedupID),
	)
}

func (c *Component) updateDone(h Host, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "esc", "enter":
		c.ClosePublish(h)
		h.SetStatus("")
	}
	return nil
}

// HelpBindings reports the modal's live key help for the footer.
func (c *Component) HelpBindings() []key.Binding {
	switch c.Publish.Phase {
	case PhaseForm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open editor")),
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhaseConfirm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y/enter", "publish")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n/esc", "cancel")),
		}
	default:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	}
}

// buildParamForm constructs the parameter form. For FIFO topics it adds the
// MessageGroupId (required) and MessageDeduplicationId (optional) fields.
func buildParamForm(isFIFO bool) form.Model {
	specs := []form.FieldSpec{
		{Name: "subject", Placeholder: "Subject (optional)"},
	}
	if isFIFO {
		specs = append(specs,
			form.FieldSpec{Name: "group_id", Placeholder: "MessageGroupId (required for FIFO)"},
			form.FieldSpec{Name: "dedup_id", Placeholder: "MessageDeduplicationId (optional)"},
		)
	}
	return form.New(specs)
}

// removeSNSTemp removes the temp file only if it is a known sns-publish temp
// (prefix "a1s-sns-publish-"). This guards against cleaning up unrelated files.
func removeSNSTemp(path string) {
	if strings.Contains(path, "a1s-sns-publish-") {
		_ = os.Remove(path)
	}
}

// PublishView renders the publish modal body. It is consumed by the
// snsPublishAdapter registered in cmd/a1s/registry.go.
func (c *Component) PublishView() string {
	s := &c.Publish
	switch s.Phase {
	case PhaseForm:
		return c.viewForm()
	case PhaseEditor:
		return "┌── SNS Publish ──────────────────────────────────\n│ $EDITOR open — write message body, save, and close\n└─────────────────────────────────────────────────"
	case PhaseConfirm:
		return c.viewConfirm()
	case PhasePublish:
		return "┌── SNS Publish ──────────────────────────────────\n│ Publishing…\n└─────────────────────────────────────────────────"
	case PhaseResult:
		return fmt.Sprintf("┌── SNS Published ────────────────────────────────\n│ Topic: %s\n│ MessageId: %s\n└─────────────────────────────────────────────────\n  esc/enter=close", s.TopicARN, s.messageID)
	case PhaseFailed:
		return "┌── SNS Publish Failed ───────────────────────────\n│ " + s.failure + "\n└─────────────────────────────────────────────────\n  esc/enter=close"
	default:
		return ""
	}
}

func (c *Component) viewForm() string {
	s := &c.Publish
	var b strings.Builder
	b.WriteString("┌── SNS Publish ──────────────────────────────────\n")
	b.WriteString("│ Topic: " + s.TopicARN + "\n")
	if s.IsFIFO {
		b.WriteString("│ Type:  FIFO (MessageGroupId required)\n")
	}
	b.WriteString("│\n")
	b.WriteString("│ Subject (optional):  " + s.paramForm.InputView("subject") + "\n")
	if s.IsFIFO {
		b.WriteString("│ MessageGroupId:      " + s.paramForm.InputView("group_id") + "\n")
		b.WriteString("│ DeduplicationId:     " + s.paramForm.InputView("dedup_id") + "\n")
	}
	if s.formErr != "" {
		b.WriteString("│\n│ ✗ " + s.formErr + "\n")
	}
	b.WriteString("└─────────────────────────────────────────────────\n")
	b.WriteString("  enter=open editor  tab=next field  esc=cancel")
	return b.String()
}

func (c *Component) viewConfirm() string {
	s := &c.Publish
	var b strings.Builder
	b.WriteString("┌── Confirm SNS Publish ──────────────────────────\n")
	b.WriteString("│ Topic:   " + s.TopicARN + "\n")
	b.WriteString(fmt.Sprintf("│ Body:    %d bytes\n", len(s.body)))
	if s.subject != "" {
		b.WriteString("│ Subject: " + s.subject + "\n")
	}
	if s.IsFIFO && s.groupID != "" {
		b.WriteString("│ GroupId: " + s.groupID + "\n")
	}
	if s.attrsFetched {
		b.WriteString(fmt.Sprintf("│ Subscribers (approx): %d\n", s.topicAttrs.SubscriptionsConfirmed))
	} else {
		b.WriteString("│ Subscribers: fetching…\n")
	}
	b.WriteString("└─────────────────────────────────────────────────\n")
	b.WriteString("  y/enter=publish  n/esc=cancel")
	return b.String()
}

//go:build integration

package main

// Headless integration tests: drive the real charm v2 tea.Program end-to-end —
// Init, the input parser, the renderer, the command scheduler, and re-arming
// waiters together. Gated behind the `integration` build tag so the default
// `go test ./...` stays fast and free of async/spinner timing.
//
//	go test -tags integration -race ./cmd/a1s
//
// teatest is unusable here (it targets the old github.com/charmbracelet/bubbletea
// Model, a different interface), so this is a small home-grown harness over the
// primitives charm.land/bubbletea/v2 exposes: WithInput/WithOutput + p.Send/Quit.

import (
	"bytes"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// syncBuf is a concurrency-safe output sink: the renderer writes from its own
// goroutine while the test reads.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type vtHarness struct {
	t    *testing.T
	p    *tea.Program
	out  *syncBuf
	pw   *io.PipeWriter
	done chan struct{}
	fm   tea.Model
}

// startVT runs m through a real headless program. A non-nil piped input means Run
// never tries to open a TTY; the ASCII color profile keeps stripped frames
// deterministic.
func startVT(t *testing.T, m model) *vtHarness {
	t.Helper()
	pr, pw := io.Pipe()
	out := &syncBuf{}
	p := tea.NewProgram(m,
		tea.WithInput(pr),
		tea.WithOutput(out),
		tea.WithColorProfile(colorprofile.Ascii),
		tea.WithoutSignals(),
		tea.WithoutCatchPanics(),
	)
	h := &vtHarness{t: t, p: p, out: out, pw: pw, done: make(chan struct{})}
	go func() { h.fm, _ = p.Run(); close(h.done) }()
	t.Cleanup(func() {
		p.Quit()
		select {
		case <-h.done:
		case <-time.After(3 * time.Second):
			p.Kill()
		}
	})
	// Settle the terminal size up front with a short bounded burst: this beats the
	// framework's startup {0,0} resize (which would pin View() to "starting…"),
	// while NOT injecting a continuous resize storm during later transitions — a
	// real terminal sends a resize on change, not 50×/sec, and the table briefly
	// desyncs columns/rows mid-transition under that storm.
	for i := 0; i < 8; i++ {
		p.Send(tea.WindowSizeMsg{Width: 100, Height: 30})
		time.Sleep(15 * time.Millisecond)
	}
	return h
}

// waitFor polls the stripped frame until it contains sub. Size is already settled
// by startVT, so this never re-sends a resize.
func (h *vtHarness) waitFor(sub string) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(ansi.Strip(h.out.String()), sub) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("waitFor(%q) timed out; last frame:\n%s", sub, ansi.Strip(h.out.String()))
}

// typeString injects keystrokes as tea.KeyPressMsgs, one per rune, through the
// real program loop. We drive via p.Send rather than raw input bytes because the
// byte->KeyPressMsg parser is charm's (well-tested upstream); what we want to
// exercise end-to-end is our own Init focus + key routing + text-input handling
// (the focus regression). The piped input (WithInput) stays open only so Run
// never falls back to opening a TTY.
func (h *vtHarness) typeString(s string) {
	h.t.Helper()
	for _, r := range s {
		h.p.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// finalModel quits the program and returns its final model for state assertions.
func (h *vtHarness) finalModel() model {
	h.t.Helper()
	h.p.Quit()
	select {
	case <-h.done:
	case <-time.After(3 * time.Second):
		h.p.Kill()
		h.t.Fatal("program did not exit on Quit()")
	}
	return h.fm.(model)
}

// TestIntegration_PromptTypingLocksFocus drives a fresh launch (which opens the
// credentials context table), opens the SDK credential prompt, and types an
// alias as raw keystrokes. This is the end-to-end guard for the focus
// regression: it exercises Init, the input parser, focus, and the text input
// together — the layers the render/behavior tests cannot reach. (It originally
// targeted the long-deleted pre-auth SSO-config screen; the live equivalent of
// "first focused input after launch" is a credentials-table prompt.)
func TestIntegration_PromptTypingLocksFocus(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := startVT(t, newModel(st, config.Config{}, config.Creds{}))

	h.waitFor("no credentials configured") // fresh start opens the credentials table
	h.typeString("s")                      // open the SDK credential prompt (alias field focused)
	h.waitFor("Create SDK Credential")
	const alias = "prod-admin"
	h.typeString(alias)

	// Assert on the FINAL MODEL, not the frame. Quit is queued after the
	// keystrokes (FIFO on the program's msg channel), so every key is applied
	// before Run returns. We read model state because the differential renderer
	// streams incremental cell updates for typing — the typed text is not a
	// contiguous substring of the captured output (a full-screen repaint, e.g. a
	// screen transition, is; that's what waitFor anchors on elsewhere). This still
	// exercises the focus regression end-to-end: open focus -> key routing ->
	// text-input append through the real loop.
	fm := h.finalModel()
	if got := fm.contexts.Table.Forms.SDK.Value(contexts.SDKAliasField); got != alias {
		t.Errorf("typed alias did not reach the focused input: got %q, want %q", got, alias)
	}
}

// TestIntegration_ResumeToResourceList drives the full AWS browse flow
// hermetically via the providers seam: a valid token + complete context resumes
// straight to the resource list, with a fake lister supplying the page. Exercises
// Init -> resume -> scope rebuild -> ListResources -> render in the real loop.
func TestIntegration_ResumeToResourceList(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fakeResources := &fakeResourceLister{
		ids:   []string{"res-alpha", "res-beta"},
		props: []string{`{"Arn":"arn:res-alpha"}`, `{"Arn":"arn:res-beta"}`},
		next:  nil,
	}
	p := providers{
		resources: func(*awsSession) resourceLister { return fakeResources },
		detail:    func(*awsSession) fetch.DetailGetter { return newFakeGetter() },
	}
	h := startVT(t, newModelWithProviders(st, completeConfig(), validCreds(), p))

	h.waitFor("res-alpha")
	if frame := ansi.Strip(h.out.String()); !strings.Contains(frame, "res-beta") {
		t.Errorf("expected both resources in the list; frame:\n%s", frame)
	}

	if fm := h.finalModel(); fm.state != screenResourceList {
		t.Errorf("final state = %v, want screenResourceList", fm.state)
	}
}

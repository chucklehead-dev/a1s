package main

// Expect-style golden tests for rendered views.
//
// These are "expect tests" in the Jane Street sense (ppx_expect): the test
// describes a scenario, the framework captures the rendered output, and on
// mismatch you accept the new output by re-running with -update, which rewrites
// the recorded expectation. Here the recorded expectation lives in a golden
// file under testdata/ (rather than an inline literal) because a full,
// width-padded terminal frame is far more reviewable as a plain-text file than
// as an escaped Go string literal.
//
//	go test ./cmd/a1s            # check against recorded frames
//	go test ./cmd/a1s -update    # accept: rewrite the golden frames
//
// View() is treated as a pure function of model state: each test constructs the
// model in the exact state to snapshot (data injected directly, list filter set
// via synchronous list methods) and renders it. We never run the message pump —
// command behaviour (filtering, pagination, AWS calls, ticks) is out of scope
// for rendering tests.
//
// Determinism for terminal UI (per the snapshot-testing gotchas):
//   - color/ANSI is stripped from the frame, so goldens are machine-independent
//     plain text and the diff is human-readable;
//   - the terminal size is pinned via a WindowSizeMsg;
//   - no wall-clock/spinner/random state appears in any snapshotted frame.

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/config"
)

var update = flag.Bool("update", false, "rewrite golden frame files with current output")

const (
	termWidth  = 100
	termHeight = 30
)

// newTestModel builds a root model with an in-memory store directed at a temp
// dir (so tests never touch real config) and a fixed terminal size.
func newTestModel(t *testing.T) model {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m := newModel(st, config.Config{}, config.Creds{})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	return m
}

// These tests treat View() as a pure function of model state. Each test
// constructs the model in the exact state to snapshot — including any list
// filter state — rather than driving commands. We do NOT run the message pump:
// command behaviour (filtering, pagination, AWS calls) is out of scope for
// rendering tests.

// step applies one state-injection message (window size, a *LoadedMsg, a page,
// a detail) and returns the updated model, discarding the command. It is only
// used for messages whose Update handler is a pure state transition; tests must
// not rely on the discarded command running.
func step(m model, msg tea.Msg) model {
	next, _ := m.Update(msg)
	return next.(model)
}

// drive applies a SEQUENCE of messages through Update synchronously, threading
// the model and DISCARDING every returned Cmd — it is step() repeated, never a
// message pump. No Cmds run, so no goroutines start and no async/AWS work fires;
// this is the deterministic way to exercise the routing state machine (global
// keys → overlay vs. screen dispatch) and stale-result drops across more than one
// message. Sequences of pure state transitions are in scope; command behaviour
// (the Cmds we drop) remains out of scope, exactly as for step().
func drive(m model, msgs ...tea.Msg) model {
	for _, msg := range msgs {
		m = step(m, msg)
	}
	return m
}

// frame renders the model's current view with color stripped, yielding a
// deterministic, machine-independent plain-text frame.
func frame(m model) string {
	return ansi.Strip(m.View().Content)
}

// ---- golden helper ---------------------------------------------------------

// assertGolden compares got against testdata/<name>.golden. With -update it
// rewrites the golden file instead (the "accept" step of the expect-test loop).
func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")

	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s (run `go test ./cmd/a1s -update` to create it): %v", path, err)
	}
	if got != string(want) {
		t.Errorf("frame mismatch for %s\n\n--- want ---\n%s\n\n--- got ---\n%s\n\nrun `go test ./cmd/a1s -update` to accept", name, string(want), got)
	}
}

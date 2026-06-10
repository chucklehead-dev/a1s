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
)

var update = flag.Bool("update", false, "rewrite golden frame files with current output")

const (
	termWidth  = 100
	termHeight = 30
)

// These tests treat View() as a pure function of model state. Each test
// constructs the model in the exact state to snapshot — including any list
// filter state — rather than driving commands. We do NOT run the message pump:
// command behaviour (filtering, pagination, AWS calls) is out of scope for
// rendering tests.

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

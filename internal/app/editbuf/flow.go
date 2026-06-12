package editbuf

// Flow is the shared "$EDITOR round-trip" every produce/write surface had
// hand-rolled: write a kind-namespaced temp file, hand the terminal to the
// editor via tea.ExecProcess, then consume the exit with Close — which
// path-matches stale closes, reads the saved buffer, applies the caller's
// strip step, classifies the outcome, and removes the temp file on every
// terminal path (the Kinesis/SFN/SQS copies leaked theirs).
//
// Flow owns only the mechanics. Each consuming flow keeps its OWN typed
// editor-closed message (built by the wrap func so the root model's type
// switch keeps routing per-flow), its own templates, read-only gates, act
// step, and status strings.

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Flow tracks one $EDITOR round-trip. The zero value is idle. Staleness is
// path-matched (the documented exception to generation-based staleness: the
// owning surface may be torn down while the ExecProcess is parked, so a gen
// guard cannot span the handoff).
type Flow struct {
	path string
}

// Active reports whether a round-trip is in flight (a live temp file exists).
func (f *Flow) Active() bool { return f.path != "" }

// Path returns the live temp-file path, "" when idle.
func (f *Flow) Path() string { return f.path }

// Open writes body to a kind-namespaced temp file (see WriteTempFile),
// records it as the live round-trip, and returns the command that opens
// $EDITOR on it. The editor exit is delivered as wrap(path, execErr) — the
// caller's own typed message. Any previously live temp file is removed first
// so an abandoned round-trip cannot leak.
func (f *Flow) Open(kind, body string, wrap func(path string, err error) tea.Msg) (tea.Cmd, error) {
	f.Abort()
	path, err := WriteTempFile(kind, body)
	if err != nil {
		return nil, err
	}
	f.path = path
	return execEditor(path, wrap), nil
}

// Reopen rewrites body to path — recreating the temp file Close removed, at
// the same path so the operator sees the same file name — re-arms the
// round-trip, and returns the command that reopens $EDITOR. Used by flows
// that annotate validation errors into the buffer and hand it back (invoke,
// dynamodb).
func (f *Flow) Reopen(path, body string, wrap func(path string, err error) tea.Msg) (tea.Cmd, error) {
	f.Abort()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return nil, err
	}
	f.path = path
	return execEditor(path, wrap), nil
}

// Abort removes the live temp file (if any) and resets the flow to idle, for
// surfaces torn down while a round-trip is parked (overlay close, re-open).
func (f *Flow) Abort() {
	if f.path != "" {
		_ = os.Remove(f.path)
		f.path = ""
	}
}

func execEditor(path string, wrap func(path string, err error) tea.Msg) tea.Cmd {
	return tea.ExecProcess(Command(path), func(execErr error) tea.Msg {
		return wrap(path, execErr)
	})
}

// ResultKind classifies one editor exit consumed by Close.
type ResultKind int

const (
	// ResultStale: the exit is for a different (superseded) round-trip; the
	// caller must ignore it. The live round-trip, if any, is untouched.
	ResultStale ResultKind = iota
	// ResultEditorErr: the editor process failed (Err set). Flow reset, temp
	// file removed.
	ResultEditorErr
	// ResultReadErr: the saved buffer could not be read back (Err set). Flow
	// reset, temp file removed.
	ResultReadErr
	// ResultEmpty: strip+trim left nothing — the conventional cancel gesture.
	// Body still carries the stripped (possibly whitespace-only) buffer for
	// flows where an empty body is a valid act (S3 allows empty objects).
	ResultEmpty
	// ResultBody: a non-empty body is ready in Body.
	ResultBody
)

// Result is the outcome of one Close.
type Result struct {
	Kind ResultKind
	// Body is the saved buffer after the caller's strip step, NOT
	// whitespace-trimmed (callers trim where their act step requires it).
	// Set for ResultEmpty and ResultBody.
	Body string
	// Err is the editor-exec or file-read failure (ResultEditorErr /
	// ResultReadErr).
	Err error
}

// Close consumes one editor exit (the path and error the wrap func captured)
// against the live round-trip. A path mismatch is ResultStale and leaves the
// flow untouched. A matching exit always resets the flow and removes the
// temp file before returning, then classifies: editor failure, read failure,
// empty-after-strip, or a ready body. strip may be nil (body used verbatim).
func (f *Flow) Close(path string, execErr error, strip func(string) string) Result {
	if f.path == "" || path != f.path {
		return Result{Kind: ResultStale}
	}
	f.path = ""
	defer os.Remove(path)
	if execErr != nil {
		return Result{Kind: ResultEditorErr, Err: execErr}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Result{Kind: ResultReadErr, Err: err}
	}
	body := string(raw)
	if strip != nil {
		body = strip(body)
	}
	if strings.TrimSpace(body) == "" {
		return Result{Kind: ResultEmpty, Body: body}
	}
	return Result{Kind: ResultBody, Body: body}
}

// StripCommentHeader removes the leading run of '#' comment lines and blank
// lines from a saved buffer, leaving everything from the first content line
// on. Produce flows seed the editor with a commented template header; this
// keeps an un-deleted header out of the record/input without touching
// comments the operator wrote inside the body.
func StripCommentHeader(s string) string {
	lines := strings.Split(s, "\n")
	var out []string
	inHeader := true
	for _, l := range lines {
		if inHeader && (strings.HasPrefix(l, "#") || strings.TrimSpace(l) == "") {
			continue
		}
		inHeader = false
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// StripCommentLines removes every line whose first non-blank character is
// '#' (editor header comments), wherever it appears in the buffer. For flows
// whose body is JSON (no comment syntax of its own), so any '#' line is ours
// or an operator annotation.
func StripCommentLines(s string) string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

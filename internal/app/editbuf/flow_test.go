package editbuf

import (
	"errors"
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// wrapNoop is a stand-in for a flow's typed editor-closed message builder.
func wrapNoop(path string, err error) tea.Msg { return struct{}{} }

// openFlow starts a round-trip with body and returns the armed flow + path.
func openFlow(t *testing.T, body string) (*Flow, string) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	var f Flow
	cmd, err := f.Open("flowtest", body, wrapNoop)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if cmd == nil {
		t.Fatal("Open returned a nil editor command")
	}
	if !f.Active() || f.Path() == "" {
		t.Fatal("flow not armed after Open")
	}
	return &f, f.Path()
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file %s still exists (stat err=%v): cleanup missed", path, err)
	}
}

func TestFlowCloseBodyCleansUp(t *testing.T) {
	f, path := openFlow(t, "# header\n\nhello world\n")
	res := f.Close(path, nil, StripCommentHeader)
	if res.Kind != ResultBody {
		t.Fatalf("Kind = %v, want ResultBody (err=%v)", res.Kind, res.Err)
	}
	if res.Body != "hello world\n" {
		t.Errorf("Body = %q, want the stripped buffer", res.Body)
	}
	if f.Active() {
		t.Error("flow still active after a matched close")
	}
	mustNotExist(t, path)
}

func TestFlowCloseEmptyCancelCleansUp(t *testing.T) {
	f, path := openFlow(t, "# only a comment header\n")
	res := f.Close(path, nil, StripCommentHeader)
	if res.Kind != ResultEmpty {
		t.Fatalf("Kind = %v, want ResultEmpty", res.Kind)
	}
	mustNotExist(t, path)
}

func TestFlowCloseEmptyKeepsWhitespaceBody(t *testing.T) {
	// Flows without an empty-cancel (S3) act on the body verbatim; ResultEmpty
	// must still carry the stripped buffer.
	f, path := openFlow(t, " \n\t\n")
	res := f.Close(path, nil, nil)
	if res.Kind != ResultEmpty {
		t.Fatalf("Kind = %v, want ResultEmpty", res.Kind)
	}
	if res.Body != " \n\t\n" {
		t.Errorf("Body = %q, want the verbatim whitespace buffer", res.Body)
	}
	mustNotExist(t, path)
}

func TestFlowCloseEditorErrorCleansUp(t *testing.T) {
	f, path := openFlow(t, "body\n")
	boom := errors.New("editor exploded")
	res := f.Close(path, boom, nil)
	if res.Kind != ResultEditorErr {
		t.Fatalf("Kind = %v, want ResultEditorErr", res.Kind)
	}
	if !errors.Is(res.Err, boom) {
		t.Errorf("Err = %v, want the exec error", res.Err)
	}
	if f.Active() {
		t.Error("flow still active after an editor error")
	}
	mustNotExist(t, path)
}

func TestFlowCloseReadErrorReported(t *testing.T) {
	f, path := openFlow(t, "body\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	res := f.Close(path, nil, nil)
	if res.Kind != ResultReadErr {
		t.Fatalf("Kind = %v, want ResultReadErr", res.Kind)
	}
	if res.Err == nil {
		t.Error("ResultReadErr without Err")
	}
	if f.Active() {
		t.Error("flow still active after a read error")
	}
}

func TestFlowCloseStaleLeavesFlowArmed(t *testing.T) {
	f, path := openFlow(t, "body\n")
	res := f.Close("/somewhere/else.yaml", nil, nil)
	if res.Kind != ResultStale {
		t.Fatalf("Kind = %v, want ResultStale", res.Kind)
	}
	if !f.Active() || f.Path() != path {
		t.Error("stale close disturbed the live round-trip")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("stale close removed the live temp file: %v", err)
	}
	// An idle flow treats every close as stale.
	f.Abort()
	if res := f.Close(path, nil, nil); res.Kind != ResultStale {
		t.Errorf("idle flow Close Kind = %v, want ResultStale", res.Kind)
	}
}

func TestFlowOpenAbortsPreviousRoundTrip(t *testing.T) {
	f, first := openFlow(t, "first\n")
	if _, err := f.Open("flowtest", "second\n", wrapNoop); err != nil {
		t.Fatal(err)
	}
	second := f.Path()
	if second == first {
		t.Fatal("second Open reused the first temp path")
	}
	mustNotExist(t, first)
	// The superseded path is now stale.
	if res := f.Close(first, nil, nil); res.Kind != ResultStale {
		t.Errorf("superseded close Kind = %v, want ResultStale", res.Kind)
	}
	if res := f.Close(second, nil, nil); res.Kind != ResultBody {
		t.Errorf("live close Kind = %v, want ResultBody", res.Kind)
	}
}

func TestFlowAbortRemovesTempFile(t *testing.T) {
	f, path := openFlow(t, "body\n")
	f.Abort()
	if f.Active() {
		t.Error("flow active after Abort")
	}
	mustNotExist(t, path)
	f.Abort() // idempotent
}

func TestFlowReopenReArmsSamePath(t *testing.T) {
	f, path := openFlow(t, "{not json\n")
	res := f.Close(path, nil, nil)
	if res.Kind != ResultBody {
		t.Fatalf("Kind = %v, want ResultBody", res.Kind)
	}
	mustNotExist(t, path)

	annotated := AnnotateErrors(res.Body, "must be valid JSON")
	cmd, err := f.Reopen(path, annotated, wrapNoop)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	if cmd == nil {
		t.Fatal("Reopen returned a nil editor command")
	}
	if f.Path() != path {
		t.Errorf("Reopen armed %q, want the original path %q", f.Path(), path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reopened file unreadable: %v", err)
	}
	if string(got) != annotated {
		t.Error("reopened file does not carry the annotated body")
	}
	// The second exit round-trips through the same Close contract.
	res2 := f.Close(path, nil, StripErrorBlock)
	if res2.Kind != ResultBody || res2.Body != "{not json\n" {
		t.Errorf("second close = (%v, %q), want the de-annotated body", res2.Kind, res2.Body)
	}
	mustNotExist(t, path)
}

func TestStripCommentHeader(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"header only", "# a\n# b\n", ""},
		{"header then body", "# a\n\nbody\n# inline kept\nrest", "body\n# inline kept\nrest"},
		{"no header", "body\n# tail", "body\n# tail"},
		{"blank lead", "\n\n# c\nbody", "body"},
		{"indented comment ends header", "# a\n # not header\nbody", " # not header\nbody"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		if got := StripCommentHeader(tc.in); got != tc.want {
			t.Errorf("%s: StripCommentHeader(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestStripCommentLines(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"header and inline", "# a\nbody\n  # indented\ntail", "body\ntail"},
		{"no comments", "body\ntail", "body\ntail"},
		{"comments only", "# a\n# b", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		if got := StripCommentLines(tc.in); got != tc.want {
			t.Errorf("%s: StripCommentLines(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

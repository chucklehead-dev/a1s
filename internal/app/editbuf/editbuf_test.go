package editbuf

import (
	"strings"
	"testing"
)

func TestEditorCommand(t *testing.T) {
	cases := []struct {
		name        string
		editor      string
		visual      string
		wantArgs    []string // excluding the path, which is always last
		wantCommand string
	}{
		{"default vi", "", "", nil, "vi"},
		{"EDITOR set", "nano", "", nil, "nano"},
		{"multi-word EDITOR", "code --wait", "", []string{"--wait"}, "code"},
		{"VISUAL fallback", "", "emacs", nil, "emacs"},
		{"EDITOR wins over VISUAL", "vim", "emacs", nil, "vim"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EDITOR", tc.editor)
			t.Setenv("VISUAL", tc.visual)
			c := Command("/tmp/doc.yaml")
			if c.Args[0] != tc.wantCommand {
				t.Errorf("command = %q, want %q (args=%v)", c.Args[0], tc.wantCommand, c.Args)
			}
			if c.Args[len(c.Args)-1] != "/tmp/doc.yaml" {
				t.Errorf("path is not the final arg: %v", c.Args)
			}
			// middle args (between command and path) must match
			mid := c.Args[1 : len(c.Args)-1]
			if len(mid) != len(tc.wantArgs) {
				t.Fatalf("middle args = %v, want %v", mid, tc.wantArgs)
			}
			for i := range mid {
				if mid[i] != tc.wantArgs[i] {
					t.Errorf("arg %d = %q, want %q", i, mid[i], tc.wantArgs[i])
				}
			}
		})
	}
}

func TestErrorBlockRoundTrip(t *testing.T) {
	body := "BucketName: x\nTags: []\n"
	ann := AnnotateErrors(body, "missing required property \"Foo\"\nsecond line")
	if !strings.HasPrefix(ann, ErrBlockStart) {
		t.Error("annotated buffer does not start with the sentinel")
	}
	if !strings.Contains(ann, "# missing required") || !strings.Contains(ann, "# second line") {
		t.Errorf("error lines not commented in:\n%s", ann)
	}
	if !strings.HasSuffix(ann, body) {
		t.Error("annotated buffer does not preserve the body at the end")
	}
	if got := StripErrorBlock(ann); got != body {
		t.Errorf("stripErrorBlock did not restore the body:\n%q", got)
	}
	// A block-free body is returned unchanged.
	if got := StripErrorBlock(body); got != body {
		t.Errorf("stripErrorBlock mutated a block-free body: %q", got)
	}
	// Re-annotating a previously-annotated buffer (strip first) must not accumulate.
	ann2 := AnnotateErrors(StripErrorBlock(ann), "new error")
	if n := strings.Count(ann2, ErrBlockStart); n != 1 {
		t.Errorf("error blocks accumulated: %d start sentinels", n)
	}
}

func TestBodyHash(t *testing.T) {
	if BodyHash("a: 1\n") != BodyHash("   a: 1   ") {
		t.Error("bodyHash is not whitespace-stable")
	}
	if BodyHash("a: 1") == BodyHash("a: 2") {
		t.Error("bodyHash collided on different content")
	}
}

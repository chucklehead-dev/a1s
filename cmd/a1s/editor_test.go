package main

import (
	"os"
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
			c := editorCommand("/tmp/doc.yaml")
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
	ann := annotateErrors(body, "missing required property \"Foo\"\nsecond line")
	if !strings.HasPrefix(ann, errBlockStart) {
		t.Error("annotated buffer does not start with the sentinel")
	}
	if !strings.Contains(ann, "# missing required") || !strings.Contains(ann, "# second line") {
		t.Errorf("error lines not commented in:\n%s", ann)
	}
	if !strings.HasSuffix(ann, body) {
		t.Error("annotated buffer does not preserve the body at the end")
	}
	if got := stripErrorBlock(ann); got != body {
		t.Errorf("stripErrorBlock did not restore the body:\n%q", got)
	}
	// A block-free body is returned unchanged.
	if got := stripErrorBlock(body); got != body {
		t.Errorf("stripErrorBlock mutated a block-free body: %q", got)
	}
	// Re-annotating a previously-annotated buffer (strip first) must not accumulate.
	ann2 := annotateErrors(stripErrorBlock(ann), "new error")
	if n := strings.Count(ann2, errBlockStart); n != 1 {
		t.Errorf("error blocks accumulated: %d start sentinels", n)
	}
}

func TestBodyHash(t *testing.T) {
	if bodyHash("a: 1\n") != bodyHash("   a: 1   ") {
		t.Error("bodyHash is not whitespace-stable")
	}
	if bodyHash("a: 1") == bodyHash("a: 2") {
		t.Error("bodyHash collided on different content")
	}
}

func TestWriteCreateTempFile(t *testing.T) {
	path, err := writeCreateTempFile("hello: world\n")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hello: world\n" {
		t.Errorf("temp file content = %q", string(b))
	}
	if !strings.HasSuffix(path, ".yaml") {
		t.Errorf("temp file should have a .yaml suffix: %q", path)
	}
}

func TestWriteEditTempFile(t *testing.T) {
	path, err := writeEditTempFile("a: 1\n")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if !strings.Contains(path, "a1s-edit-") || !strings.HasSuffix(path, ".yaml") {
		t.Errorf("edit temp file should be a1s-edit-*.yaml: %q", path)
	}
}

// removeIfTemp must clean up BOTH flows' temp files but refuse to delete anything
// that isn't one of ours (a stale/foreign path).
func TestRemoveIfTempRecognisesBothFlows(t *testing.T) {
	for _, write := range []func(string) (string, error){writeCreateTempFile, writeEditTempFile} {
		path, err := write("x: 1\n")
		if err != nil {
			t.Fatal(err)
		}
		removeIfTemp(path)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("removeIfTemp did not delete %q", path)
		}
	}
	// A foreign path is never touched.
	foreign, err := os.CreateTemp(t.TempDir(), "not-ours-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	foreign.Close()
	removeIfTemp(foreign.Name())
	if _, err := os.Stat(foreign.Name()); err != nil {
		t.Errorf("removeIfTemp deleted a foreign file %q", foreign.Name())
	}
}

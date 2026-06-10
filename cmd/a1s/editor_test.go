package main

import (
	"os"
	"strings"
	"testing"
)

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

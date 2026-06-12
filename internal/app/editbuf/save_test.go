package editbuf

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteNewFileWritesBody(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "msg.txt")
	if err := WriteNewFile(path, []byte("hello body")); err != nil {
		t.Fatalf("WriteNewFile: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "hello body" {
		t.Fatalf("body = %q, want %q", got, "hello body")
	}
}

func TestWriteNewFileRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "exists.txt")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := WriteNewFile(path, []byte("replacement")); err == nil {
		t.Fatal("expected an error overwriting an existing file, got nil")
	}
	// The original content must be untouched.
	got, _ := os.ReadFile(path)
	if string(got) != "original" {
		t.Fatalf("existing file was modified: %q", got)
	}
}

func TestSaveSlug(t *testing.T) {
	cases := map[string]string{
		"AWS::SQS::Queue":      "aws-sqs-queue",
		"my-stream.fifo":       "my-stream-fifo",
		"  ":                   "save",
		"":                     "save",
		"Order#42":             "order-42",
		"AWS::DynamoDB::Table": "aws-dynamodb-table",
		"---":                  "save",
	}
	for in, want := range cases {
		if got := SaveSlug(in); got != want {
			t.Errorf("SaveSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

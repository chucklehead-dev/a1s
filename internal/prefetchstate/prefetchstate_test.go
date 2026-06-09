package prefetchstate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetNeedsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Needs("AWS::S3::Bucket") {
		t.Error("unrecorded type should not need prefetch")
	}
	if err := s.Set("AWS::S3::Bucket", true); err != nil {
		t.Fatal(err)
	}
	if !s.Needs("AWS::S3::Bucket") {
		t.Error("type recorded true should need prefetch")
	}
	// Reload from disk → persisted.
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.Needs("AWS::S3::Bucket") {
		t.Error("prefetch membership did not persist across Open")
	}
}

func TestSetFlipRemovesAndPersists(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	_ = s.Set("AWS::EC2::Instance", true)
	if err := s.Set("AWS::EC2::Instance", false); err != nil {
		t.Fatal(err)
	}
	if s.Needs("AWS::EC2::Instance") {
		t.Error("flipping to false should remove the type")
	}
	s2, _ := Open(dir)
	if s2.Needs("AWS::EC2::Instance") {
		t.Error("removal did not persist")
	}
}

func TestSetUnchangedDoesNotRewrite(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	// Setting an absent type to false is a no-op: the file should not be created.
	if err := s.Set("AWS::S3::Bucket", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "prefetch.yaml")); !os.IsNotExist(err) {
		t.Error("a no-op Set should not create/rewrite the state file")
	}
}

func TestYAMLFormat(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	_ = s.Set("AWS::S3::Bucket", true)
	_ = s.Set("AWS::EC2::Instance", true)
	data, err := os.ReadFile(filepath.Join(dir, "prefetch.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, "prefetchTypes:") {
		t.Errorf("expected a prefetchTypes YAML key:\n%s", got)
	}
	// Sorted, so EC2 precedes S3.
	if strings.Index(got, "AWS::EC2::Instance") > strings.Index(got, "AWS::S3::Bucket") {
		t.Errorf("entries should be sorted:\n%s", got)
	}
}

func TestCorruptToleratedAsEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prefetch.yaml"), []byte(":\n  not: [valid"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("corrupt state should not fail Open: %v", err)
	}
	if s.Needs("anything") {
		t.Error("corrupt state should load as empty")
	}
}

func TestNilStoreSafe(t *testing.T) {
	var s *Store
	if s.Needs("T") {
		t.Error("nil Needs must be false")
	}
	if err := s.Set("T", true); err != nil {
		t.Errorf("nil Set must be a no-op: %v", err)
	}
}

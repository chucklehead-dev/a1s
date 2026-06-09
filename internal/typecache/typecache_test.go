package typecache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPutGetRoundTrip(t *testing.T) {
	c, err := Open(t.TempDir(), 14*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := Description{
		TypeName:         "AWS::S3::Bucket",
		Schema:           `{"properties":{"BucketName":{"type":"string"}}}`,
		ProvisioningType: "FULLY_MUTABLE",
	}
	if err := c.Put(want); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok := c.Get("AWS::S3::Bucket")
	if !ok {
		t.Fatal("Get reported a miss after Put")
	}
	if got.Schema != want.Schema || got.ProvisioningType != want.ProvisioningType || got.TypeName != want.TypeName {
		t.Errorf("round-trip mismatch: got %+v want %+v", got, want)
	}
	if got.FetchedAt.IsZero() {
		t.Error("Put did not stamp FetchedAt")
	}
}

func TestGetMissOnMissing(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get("AWS::EC2::Instance"); ok {
		t.Error("Get reported a hit for an unwritten entry")
	}
}

func TestGetStaleIsMiss(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return base }
	if err := c.Put(Description{TypeName: "AWS::SQS::Queue", Schema: "{}"}); err != nil {
		t.Fatal(err)
	}
	// Within TTL: hit.
	c.now = func() time.Time { return base.Add(30 * time.Minute) }
	if _, ok := c.Get("AWS::SQS::Queue"); !ok {
		t.Error("entry within TTL should be a hit")
	}
	// Past TTL: miss.
	c.now = func() time.Time { return base.Add(2 * time.Hour) }
	if _, ok := c.Get("AWS::SQS::Queue"); ok {
		t.Error("entry past TTL should be a miss")
	}
}

func TestZeroTTLNeverStale(t *testing.T) {
	c, err := Open(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return base }
	if err := c.Put(Description{TypeName: "AWS::S3::Bucket", Schema: "{}"}); err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return base.Add(10 * 365 * 24 * time.Hour) }
	if _, ok := c.Get("AWS::S3::Bucket"); !ok {
		t.Error("with ttl<=0 an entry should never go stale")
	}
}

// The cache is global (type-name keyed, not region/account scoped): an entry
// written in one context is served in any other.
func TestGlobalSharing(t *testing.T) {
	c, err := Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Put(Description{TypeName: "AWS::S3::Bucket", Schema: `{"x":1}`}); err != nil {
		t.Fatal(err)
	}
	// Same process, no region/account threading — a single global entry.
	if got, ok := c.Get("AWS::S3::Bucket"); !ok || got.Schema != `{"x":1}` {
		t.Errorf("global entry not shared: ok=%v got=%+v", ok, got)
	}
}

func TestSanitizeFilename(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Put(Description{TypeName: "AWS::S3::Bucket", Schema: "{}"}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "types", "AWS__S3__Bucket.json")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("expected sanitized path %s to exist: %v", want, err)
	}
}

func TestSanitizeNoTraversal(t *testing.T) {
	// A pathological type name can't escape the cache dir: ".." sanitizes to "__".
	if got := sanitize(".."); got == ".." || got == "." {
		t.Errorf("sanitize(%q) = %q, must not be a traversal segment", "..", got)
	}
	if got := sanitize("a/b"); got == "a/b" {
		t.Error("sanitize must not preserve path separators")
	}
}

func TestNilCacheSafe(t *testing.T) {
	var c *Cache
	if _, ok := c.Get("T"); ok {
		t.Error("nil cache Get must be a miss")
	}
	if err := c.Put(Description{TypeName: "T"}); err != nil {
		t.Errorf("nil cache Put must be a no-op, got %v", err)
	}
}

func TestGetCorruptIsMiss(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	path := c.path("AWS::S3::Bucket")
	if err := os.WriteFile(path, []byte("not json{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get("AWS::S3::Bucket"); ok {
		t.Error("corrupt entry should be a miss")
	}
}

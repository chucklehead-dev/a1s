// Package typecache is a persistent, on-disk cache of CloudFormation resource
// type descriptions (the DescribeType result: schema + provisioning type) under
// the user cache dir (os.UserCacheDir). It exists so the column picker, create, and edit flows —
// all of which need a type's schema — don't re-issue DescribeType for every type
// the user touches, within a session and across sessions.
//
// Entries are keyed by **type name alone** — the cache is global, NOT scoped by
// region or account. Public AWS resource-type schemas are identical across regions,
// so a global cache shares them (and avoids re-fetching when the user switches
// region). The trade-off, accepted for now: a private/third-party type registered
// differently across accounts/regions would collide on its name; revisit by adding
// a scope dimension to the key if that becomes a real concern.
//
// It is deliberately dependency-free (no AWS, bubbletea, or model types) so it
// stays a clean unit-testable seam, mirroring internal/config and internal/props.
// All methods are nil-safe so callers can run without a cache wired (tests, or a
// cache that failed to open): a nil *Cache is a permanent miss / no-op.
package typecache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Description is the cached subset of a CloudFormation DescribeType result. The
// schema feeds the column picker + create/edit skeleton + validation;
// ProvisioningType drives the NON_PROVISIONABLE create block and the IMMUTABLE
// edit warning. Description and DeprecatedStatus feed the `types` table's
// Description and Status cells. FetchedAt stamps when it was cached, for TTL
// freshness. The two text fields are append-only JSON (omitempty), so older
// cache entries written before they existed still decode cleanly as a hit.
type Description struct {
	TypeName         string    `json:"typeName"`
	Schema           string    `json:"schema"`
	ProvisioningType string    `json:"provisioningType"`
	Description      string    `json:"description,omitempty"`
	DeprecatedStatus string    `json:"deprecatedStatus,omitempty"`
	FetchedAt        time.Time `json:"fetchedAt"`
}

// Cache is a directory of cached type descriptions, one JSON file per
// (region, typeName), with a freshness TTL.
type Cache struct {
	dir string        // the <user-cache>/a1s/types directory
	ttl time.Duration // entries older than this are treated as a miss (0 = never stale)
	now func() time.Time
}

// Dir resolves the base cache directory holding the type cache. Precedence:
// explicit override > os.UserCacheDir()/a1s. os.UserCacheDir resolves
// $XDG_CACHE_HOME (or ~/.cache) on Unix and the platform cache dir on macOS
// (~/Library/Caches) and Windows (%LocalAppData%), so the path ports correctly
// rather than hardcoding the Unix env var. The scope cache (internal/scopecache)
// and the prefetch state (internal/prefetchstate) share this base.
func Dir(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "a1s"), nil
}

// Open prepares a Cache under base/types (creating it if needed) with the given
// freshness TTL. A zero/negative ttl disables staleness (entries never expire).
func Open(base string, ttl time.Duration) (*Cache, error) {
	dir := filepath.Join(base, "types")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create type cache dir: %w", err)
	}
	return &Cache{dir: dir, ttl: ttl, now: time.Now}, nil
}

// clock returns the cache's time source, defaulting to time.Now so a Cache built
// without Open (or with now left nil) still works.
func (c *Cache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// Get returns the cached description for typeName and whether it was a usable hit.
// Missing, unreadable, corrupt, and stale (older than the TTL) entries all report
// a miss so the caller re-fetches.
func (c *Cache) Get(typeName string) (Description, bool) {
	if c == nil {
		return Description{}, false
	}
	data, err := os.ReadFile(c.path(typeName))
	if err != nil {
		return Description{}, false
	}
	var d Description
	if err := json.Unmarshal(data, &d); err != nil {
		return Description{}, false
	}
	if c.ttl > 0 && c.clock().Sub(d.FetchedAt) > c.ttl {
		return Description{}, false
	}
	return d, true
}

// Put persists a description keyed by d.TypeName. FetchedAt is stamped to now when
// unset (the describer doesn't know cache semantics). The write is atomic (temp
// file + rename) so a crash mid-write can't leave a torn entry.
func (c *Cache) Put(d Description) error {
	if c == nil {
		return nil
	}
	if d.FetchedAt.IsZero() {
		d.FetchedAt = c.clock()
	}
	path := c.path(d.TypeName)
	data, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("encode type description: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*.json")
	if err != nil {
		return fmt.Errorf("create temp type entry: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once renamed; cleans up on any error path
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write type entry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close type entry: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename type entry: %w", err)
	}
	return nil
}

// path is the on-disk location for a typeName entry. The name is sanitized so a
// type like "AWS::S3::Bucket" maps to a safe filename ("AWS__S3__Bucket.json") and
// no input can escape the cache directory.
func (c *Cache) path(typeName string) string {
	return filepath.Join(c.dir, sanitize(typeName)+".json")
}

// sanitize reduces a path segment to a safe charset, mapping everything outside
// [A-Za-z0-9-] to '_'. Dots are intentionally mapped too, so a segment can never
// be "." or ".." (path traversal); the ".json" extension is added by path(), not
// derived from input.
func sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

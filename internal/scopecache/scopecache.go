// Package scopecache is a persistent, on-disk cache of discovery lists used by
// scope and context pickers. Account/role combinations, enabled regions, and
// CloudFormation resource-type names are slow enough to fetch repeatedly that
// caching them across sessions keeps context workflows responsive.
//
// Entries are keyed by stable context ids when they derive from user contexts,
// and by global/scope keys when the data is not credential-specific. Context
// entries also carry a non-secret fingerprint so a cache hit is rejected when the
// source context shape has changed.
//
// Like internal/typecache it is dependency-free (no AWS/bubbletea/model types) —
// it stores plain []string lists, and the caller rebuilds list items from them —
// and all methods are nil-safe, so the model runs without a cache wired (tests, or
// a cache that failed to open): a nil *Cache is a permanent miss / no-op.
package scopecache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Cache is a directory of cached scope lists with a freshness TTL.
type Cache struct {
	dir string        // <base>/scope
	ttl time.Duration // entries older than this are a miss (0 = never stale)
	now func() time.Time
}

type AccountRole struct {
	AccountID   string `json:"accountId"`
	AccountName string `json:"accountName,omitempty"`
	RoleName    string `json:"roleName"`
}

type Region struct {
	Name      string `json:"name"`
	OptStatus string `json:"optStatus,omitempty"`
}

// entry is the on-disk form: a string list plus when it was cached.
type entry struct {
	Items     []string  `json:"items"`
	FetchedAt time.Time `json:"fetchedAt"`
}

type accountRoleEntry struct {
	Fingerprint string        `json:"fingerprint"`
	Items       []AccountRole `json:"items"`
	FetchedAt   time.Time     `json:"fetchedAt"`
}

type regionEntry struct {
	Fingerprint string    `json:"fingerprint"`
	Items       []Region  `json:"items"`
	FetchedAt   time.Time `json:"fetchedAt"`
}

// Open prepares a Cache under base/scope (creating it) with the given TTL. A
// zero/negative ttl disables staleness. base is the same a1s cache root used by
// internal/typecache (resolve it via typecache.Dir).
func Open(base string, ttl time.Duration) (*Cache, error) {
	dir := filepath.Join(base, "scope")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create scope cache dir: %w", err)
	}
	return &Cache{dir: dir, ttl: ttl, now: time.Now}, nil
}

func (c *Cache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// GetAccountRoles / PutAccountRoles cache non-sensitive SSO account/role rows
// for an SSO context. The fingerprint is checked on read so changed start URLs
// or SSO regions miss instead of serving rows for the old portal.
func (c *Cache) GetAccountRoles(ssoContextID, fingerprint string) ([]AccountRole, bool) {
	if c == nil {
		return nil, false
	}
	data, err := os.ReadFile(c.accountRolesPath(ssoContextID))
	if err != nil {
		return nil, false
	}
	var e accountRoleEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, false
	}
	if e.Fingerprint != fingerprint {
		return nil, false
	}
	if c.stale(e.FetchedAt) {
		return nil, false
	}
	return e.Items, true
}

func (c *Cache) PutAccountRoles(ssoContextID, fingerprint string, roles []AccountRole) error {
	if c == nil {
		return nil
	}
	return c.putAccountRoles(c.accountRolesPath(ssoContextID), accountRoleEntry{
		Fingerprint: fingerprint,
		Items:       roles,
		FetchedAt:   c.clock(),
	})
}

func (c *Cache) DeleteAccountRoles(ssoContextID string) error {
	if c == nil {
		return nil
	}
	return removeCachePath(c.accountRolesPath(ssoContextID))
}

// GetCredentialRegions / PutCredentialRegions cache enabled region rows for a
// credential context. The fingerprint rejects stale rows when provider payload or
// resolved identity fields changed.
func (c *Cache) GetCredentialRegions(credentialContextID, fingerprint string) ([]Region, bool) {
	if c == nil {
		return nil, false
	}
	data, err := os.ReadFile(c.credentialRegionsPath(credentialContextID))
	if err != nil {
		return nil, false
	}
	var e regionEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, false
	}
	if e.Fingerprint != fingerprint {
		return nil, false
	}
	if c.stale(e.FetchedAt) {
		return nil, false
	}
	return e.Items, true
}

func (c *Cache) PutCredentialRegions(credentialContextID, fingerprint string, regions []Region) error {
	if c == nil {
		return nil
	}
	return c.putRegions(c.credentialRegionsPath(credentialContextID), regionEntry{
		Fingerprint: fingerprint,
		Items:       regions,
		FetchedAt:   c.clock(),
	})
}

func (c *Cache) DeleteCredentialRegions(credentialContextID string) error {
	if c == nil {
		return nil
	}
	return removeCachePath(c.credentialRegionsPath(credentialContextID))
}

// GetGlobalTypes / PutGlobalTypes cache the public CloudFormation type names
// independent of account and region.
func (c *Cache) GetGlobalTypes() ([]string, bool) {
	if c == nil {
		return nil, false
	}
	return c.get(c.globalTypesPath())
}

func (c *Cache) PutGlobalTypes(types []string) error {
	if c == nil {
		return nil
	}
	return c.put(c.globalTypesPath(), types)
}

// GetTypes / PutTypes cache the resource-type names for an (account, region).
func (c *Cache) GetTypes(accountID, region string) ([]string, bool) {
	if c == nil {
		return nil, false
	}
	return c.get(c.typesPath(accountID, region))
}

func (c *Cache) PutTypes(accountID, region string, types []string) error {
	if c == nil {
		return nil
	}
	return c.put(c.typesPath(accountID, region), types)
}

func (c *Cache) accountRolesPath(ssoContextID string) string {
	return filepath.Join(c.dir, "sso", sanitize(ssoContextID), "account_roles.json")
}

func (c *Cache) credentialRegionsPath(credentialContextID string) string {
	return filepath.Join(c.dir, "credentials", sanitize(credentialContextID), "regions.json")
}

func (c *Cache) globalTypesPath() string {
	return filepath.Join(c.dir, "types.json")
}

func (c *Cache) typesPath(accountID, region string) string {
	return filepath.Join(c.dir, sanitize(accountID), sanitize(region), "types.json")
}

func (c *Cache) stale(fetchedAt time.Time) bool {
	return c.ttl > 0 && c.clock().Sub(fetchedAt) > c.ttl
}

// get reads + TTL-checks an entry. Missing, unreadable, corrupt, and stale entries
// all report a miss so the caller re-fetches.
func (c *Cache) get(path string) ([]string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var e entry
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, false
	}
	if c.stale(e.FetchedAt) {
		return nil, false
	}
	return e.Items, true
}

// put writes an entry atomically (temp file + rename) so a crash mid-write can't
// leave a torn entry.
func (c *Cache) put(path string, items []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create scope cache subdir: %w", err)
	}
	data, err := json.Marshal(entry{Items: items, FetchedAt: c.clock()})
	if err != nil {
		return fmt.Errorf("encode scope entry: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*.json")
	if err != nil {
		return fmt.Errorf("create temp scope entry: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write scope entry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close scope entry: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename scope entry: %w", err)
	}
	return nil
}

func (c *Cache) putAccountRoles(path string, e accountRoleEntry) error {
	return putJSON(path, e)
}

func (c *Cache) putRegions(path string, e regionEntry) error {
	return putJSON(path, e)
}

func putJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create scope cache subdir: %w", err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode scope entry: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*.json")
	if err != nil {
		return fmt.Errorf("create temp scope entry: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write scope entry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close scope entry: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename scope entry: %w", err)
	}
	return nil
}

func removeCachePath(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// sanitize reduces a path segment to a safe charset (everything outside
// [A-Za-z0-9-] → '_'), so an account id or region can never escape the cache dir
// (dots map too, so "." / ".." can't appear). Mirrors internal/typecache.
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

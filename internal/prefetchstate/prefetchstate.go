// Package prefetchstate persists the set of CloudFormation resource types whose
// list rows need a GetResource detail PREFETCH — i.e. types whose ListResources
// returns only the primary identifier, or whose selected columns include
// properties ListResources doesn't return. A type ABSENT from the set doesn't need
// prefetch (its columns come straight from the ListResources page), so the browser
// can skip the background detail fan-out for it; full detail is still fetched on
// demand when the user opens the resource.
//
// The set is stored as YAML (prefetch.yaml) under the same user cache dir as the
// type and scope caches (the caller passes that base to Open — see typecache.Dir,
// which uses os.UserCacheDir for cross-platform portability). It lives with the
// caches rather than a separate XDG_STATE_HOME location because it is regenerable —
// re-derived on every first page (and on a column change), so it self-heals if a
// type's ListResources shape changes and losing it costs nothing — and Go's stdlib
// has no os.UserStateDir to resolve a state dir portably. All methods are nil-safe
// so the model runs without a store wired (tests, or a cache dir that failed to
// open).
package prefetchstate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"gopkg.in/yaml.v3"
)

// doc is the on-disk YAML shape.
type doc struct {
	PrefetchTypes []string `yaml:"prefetchTypes"`
}

// Store is the in-memory set of prefetch-needing type names, backed by a YAML file.
type Store struct {
	path string
	mu   sync.Mutex
	set  map[string]bool // present+true ⇒ needs prefetch
}

// Open loads (creating the dir) the prefetch state from dir/prefetch.yaml. A
// missing file is not an error (empty set); a corrupt file is tolerated by
// starting fresh (it is only an optimization).
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	s := &Store{path: filepath.Join(dir, "prefetch.yaml"), set: map[string]bool{}}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("read prefetch state: %w", err)
	}
	var d doc
	if err := yaml.Unmarshal(data, &d); err != nil {
		return s, nil // corrupt: start fresh
	}
	for _, t := range d.PrefetchTypes {
		s.set[t] = true
	}
	return s, nil
}

// Needs reports whether typeName is recorded as needing detail prefetch. A nil
// store and an unrecorded type both report false (the model treats a nil store as
// "feature disabled" and prefetches everything — see model.shouldPrefetchDetails).
func (s *Store) Needs(typeName string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set[typeName]
}

// Set records whether typeName needs prefetch, persisting the file (atomically)
// only when the membership actually flips. No-op on a nil store.
func (s *Store) Set(typeName string, needs bool) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set[typeName] == needs {
		return nil // unchanged
	}
	if needs {
		s.set[typeName] = true
	} else {
		delete(s.set, typeName)
	}
	return s.save()
}

// save writes the sorted set to the YAML file atomically (temp + rename), so a
// crash mid-write can't leave a torn file. Caller holds the mutex.
func (s *Store) save() error {
	names := make([]string, 0, len(s.set))
	for t := range s.set {
		names = append(names, t)
	}
	slices.Sort(names)
	data, err := yaml.Marshal(doc{PrefetchTypes: names})
	if err != nil {
		return fmt.Errorf("encode prefetch state: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".tmp-*.yaml")
	if err != nil {
		return fmt.Errorf("create temp prefetch state: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write prefetch state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close prefetch state: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("rename prefetch state: %w", err)
	}
	return nil
}

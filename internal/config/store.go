package config

// This file owns the non-sensitive config.yaml persistence: directory
// resolution, the Store wiring, and load/save with the v3 schema gate.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Store wires the non-sensitive config (yaml.v3) and the sensitive CredStore
// together so the rest of the program can persist either independently.
type Store struct {
	dir   string
	Creds CredStore
}

// Dir resolves the directory holding config.yaml + credentials.yaml.
// Precedence: explicit override > os.UserConfigDir()/a1s. os.UserConfigDir
// resolves $XDG_CONFIG_HOME (or ~/.config) on Unix and the platform-appropriate
// location on macOS (~/Library/Application Support) and Windows (%AppData%), so
// the path ports correctly rather than hardcoding the Unix env var.
func Dir(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "a1s"), nil
}

// NewStore prepares a Store rooted at dir, creating the directory if needed.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}
	return &Store{
		dir:   dir,
		Creds: &fileCredStore{dir: dir},
	}, nil
}

// configPath is the non-sensitive config file path.
func (s *Store) configPath() string { return filepath.Join(s.dir, "config.yaml") }

// ThemesDir is the directory holding user skin files, one
// <name>.yaml per skin (the Config.Skin namespace alongside the built-ins).
// The directory is optional and never created by the store.
func (s *Store) ThemesDir() string { return filepath.Join(s.dir, "themes") }

// LoadConfig reads config.yaml into a Config via yaml.v3. A missing file is not
// an error; it yields a materialized current-default config. Existing files must
// use the current v3 schema. yaml.v3 (not viper) is used so map keys — notably
// the resource-type names in Columns — keep their exact case.
func (s *Store) LoadConfig() (Config, error) {
	data, err := os.ReadFile(s.configPath())
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return Config{}, unsupportedConfigVersionError(0)
	}
	var marker struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal(data, &marker); err != nil {
		return Config{}, fmt.Errorf("parse config version: %w", err)
	}
	if marker.Version != CurrentConfigVersion {
		return Config{}, unsupportedConfigVersionError(marker.Version)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

func unsupportedConfigVersionError(version int) error {
	return fmt.Errorf("unsupported config schema version %d; this build requires version %d. Run \"a1s --reset-config\" to write fresh defaults, or manually convert config.yaml to the v3 scope schema", version, CurrentConfigVersion)
}

// ConfigExists reports whether config.yaml is present on disk. It is the
// first-launch discriminator: a missing file means the user has never had a
// config seeded (LoadConfig returns in-memory defaults for it).
func (s *Store) ConfigExists() (bool, error) {
	_, err := os.Stat(s.configPath())
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("stat config: %w", err)
}

// SeedDefaultsIfMissing writes DefaultConfig() to config.yaml when no config
// file exists yet (first launch), so the materialized defaults — including the
// built-in metrics catalog — are visible and editable on disk. It is a no-op
// when a config already exists: the persisted file is authoritative afterwards
// (seed-only-on-create), so a user's edits or deletions are never overwritten.
// Returns true when a seed was written.
func (s *Store) SeedDefaultsIfMissing() (bool, error) {
	exists, err := s.ConfigExists()
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	if err := s.SaveConfig(DefaultConfig()); err != nil {
		return false, err
	}
	return true, nil
}

// SaveConfig writes the non-sensitive config back to config.yaml via yaml.v3.
func (s *Store) SaveConfig(cfg Config) error {
	if cfg.Version == 0 {
		cfg.Version = CurrentConfigVersion
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.WriteFile(s.configPath(), data, 0o644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

type resetConfigResult struct {
	configDir string
	cacheDir  string
}

func resetConfigFromFlags(configDirFlag, cacheDirFlag string) (resetConfigResult, error) {
	configDir, err := config.Dir(configDirFlag)
	if err != nil {
		return resetConfigResult{}, err
	}
	cacheDir, err := typecache.Dir(cacheDirFlag)
	if err != nil {
		return resetConfigResult{}, err
	}
	return resetConfigRoots(configDir, cacheDir)
}

func resetConfigRoots(configDir, cacheDir string) (resetConfigResult, error) {
	safeConfigDir, err := validateResetRoot("config", configDir)
	if err != nil {
		return resetConfigResult{}, err
	}
	safeCacheDir, err := validateResetRoot("cache", cacheDir)
	if err != nil {
		return resetConfigResult{}, err
	}

	for _, root := range uniquePaths(safeConfigDir, safeCacheDir) {
		if err := os.RemoveAll(root); err != nil {
			return resetConfigResult{}, fmt.Errorf("clear %s: %w", root, err)
		}
	}

	st, err := config.NewStore(safeConfigDir)
	if err != nil {
		return resetConfigResult{}, err
	}
	if err := st.SaveConfig(config.DefaultConfig()); err != nil {
		return resetConfigResult{}, err
	}
	if err := st.Creds.Save(config.Creds{}); err != nil {
		return resetConfigResult{}, err
	}
	if err := os.MkdirAll(safeCacheDir, 0o755); err != nil {
		return resetConfigResult{}, fmt.Errorf("create cache dir: %w", err)
	}
	return resetConfigResult{configDir: safeConfigDir, cacheDir: safeCacheDir}, nil
}

func validateResetRoot(label, root string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("%s reset root is empty", label)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve %s reset root: %w", label, err)
	}
	clean := filepath.Clean(abs)
	if clean == string(filepath.Separator) {
		return "", fmt.Errorf("refusing to reset %s root %q", label, clean)
	}
	if home, err := os.UserHomeDir(); err == nil && clean == filepath.Clean(home) {
		return "", fmt.Errorf("refusing to reset %s root %q", label, clean)
	}
	if cwd, err := os.Getwd(); err == nil && clean == filepath.Clean(cwd) {
		return "", fmt.Errorf("refusing to reset %s root %q", label, clean)
	}
	return clean, nil
}

func uniquePaths(paths ...string) []string {
	seen := make(map[string]bool, len(paths))
	unique := make([]string, 0, len(paths))
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		unique = append(unique, path)
	}
	return unique
}

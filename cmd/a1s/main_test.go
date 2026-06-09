package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// changedSet builds a cmd.Flags().Changed-style predicate from a set of flag
// names that were "set on the command line".
func changedSet(names ...string) func(string) bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return func(name string) bool { return set[name] }
}

func TestRootCmdVersion(t *testing.T) {
	cmd := rootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := out.String()
	for _, want := range []string{"a1s", "dev", "commit none", "built unknown"} {
		if !strings.Contains(got, want) {
			t.Fatalf("version output %q missing %q", got, want)
		}
	}
}

func TestResolveFetchOverrides_NoFlagsKeepsBase(t *testing.T) {
	base := config.FetchSettings{PageSize: 25, PrefetchPages: 2, PrefetchAhead: 100, DetailFetchers: 8, RatePerSecond: 5}
	got := resolveFetchOverrides(base, fetchFlags{
		// Non-zero flag values present, but none reported as changed: must be ignored.
		pageSize: 999, prefetchPages: 9, prefetchAhead: 9, detailFetchers: 9, rate: 9,
	}, changedSet())
	if got != base {
		t.Errorf("no flags changed should keep base: got %+v, want %+v", got, base)
	}
}

func TestResolveFetchOverrides_SubsetOverrides(t *testing.T) {
	base := config.FetchSettings{PageSize: 25, PrefetchPages: 2, PrefetchAhead: 100, DetailFetchers: 8, RatePerSecond: 5}
	got := resolveFetchOverrides(base, fetchFlags{
		pageSize: 50, rate: 12.5,
	}, changedSet("page-size", "rate"))

	if got.PageSize != 50 {
		t.Errorf("PageSize = %d, want 50 (overridden)", got.PageSize)
	}
	if got.RatePerSecond != 12.5 {
		t.Errorf("RatePerSecond = %v, want 12.5 (overridden)", got.RatePerSecond)
	}
	// Untouched flags keep the base values.
	if got.PrefetchPages != 2 || got.PrefetchAhead != 100 || got.DetailFetchers != 8 {
		t.Errorf("unset flags changed: %+v", got)
	}
}

func TestResolveFetchOverrides_ZeroIsAppliedWhenChanged(t *testing.T) {
	// A flag explicitly set to 0 IS applied (changed=true). 0 then flows to
	// FetchConfig() which restores the default — but resolveFetchOverrides itself
	// must honor the explicit set, not silently keep the base.
	base := config.FetchSettings{PageSize: 25}
	got := resolveFetchOverrides(base, fetchFlags{pageSize: 0}, changedSet("page-size"))
	if got.PageSize != 0 {
		t.Errorf("PageSize = %d, want 0 (explicit set honored)", got.PageSize)
	}
}

func TestResolveFetchOverrides_AllOverridden(t *testing.T) {
	got := resolveFetchOverrides(config.FetchSettings{}, fetchFlags{
		pageSize: 10, prefetchPages: 3, prefetchAhead: 200, detailFetchers: 4, rate: 7.5,
	}, changedSet("page-size", "prefetch-pages", "prefetch-ahead", "detail-fetchers", "rate"))
	want := config.FetchSettings{PageSize: 10, PrefetchPages: 3, PrefetchAhead: 200, DetailFetchers: 4, RatePerSecond: 7.5}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadStartupCredsPromptsForEncryptedCredentials(t *testing.T) {
	dir := t.TempDir()
	st, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	want := config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": {ClientID: "client-123", ClientSecret: "secret-xyz"},
	}}
	if err := st.Creds.SetPassphrase("correct-passphrase"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	if err := st.Creds.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	locked, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore locked: %v", err)
	}

	oldReader := readCredentialPassphrase
	t.Cleanup(func() { readCredentialPassphrase = oldReader })
	attempts := []string{"wrong-passphrase", "correct-passphrase"}
	readCredentialPassphrase = func(_ io.Writer, _ string) (string, error) {
		if len(attempts) == 0 {
			t.Fatal("unexpected passphrase prompt")
		}
		next := attempts[0]
		attempts = attempts[1:]
		return next, nil
	}

	cmd := rootCmd()
	var errOut bytes.Buffer
	cmd.SetErr(&errOut)
	got, err := loadStartupCreds(cmd, locked)
	if err != nil {
		t.Fatalf("loadStartupCreds: %v", err)
	}
	if !reflect.DeepEqual(got.SSORegistrations, want.SSORegistrations) {
		t.Fatalf("creds = %#v, want %#v", got.SSORegistrations, want.SSORegistrations)
	}
	if len(attempts) != 0 {
		t.Fatalf("unused passphrase attempts = %v", attempts)
	}
	if !strings.Contains(errOut.String(), "invalid credentials passphrase") {
		t.Fatalf("stderr missing retry warning: %q", errOut.String())
	}
}

func TestLoadStartupCredsDoesNotPromptWithoutEncryptedCredentials(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	oldReader := readCredentialPassphrase
	t.Cleanup(func() { readCredentialPassphrase = oldReader })
	readCredentialPassphrase = func(_ io.Writer, _ string) (string, error) {
		t.Fatal("passphrase reader should not be called")
		return "", nil
	}
	cmd := rootCmd()
	got, err := loadStartupCreds(cmd, st)
	if err != nil {
		t.Fatalf("loadStartupCreds: %v", err)
	}
	if !got.IsZero() {
		t.Fatalf("creds = %#v, want zero", got)
	}
}

func TestResetConfigFlagClearsAndRewritesFiles(t *testing.T) {
	root := t.TempDir()
	configDir := filepath.Join(root, "config")
	cacheDir := filepath.Join(root, "cache")
	mustMkdir(t, filepath.Join(configDir, "stale-subdir"))
	mustMkdir(t, filepath.Join(cacheDir, "types"))
	mustWriteFile(t, filepath.Join(configDir, "config.yaml"), []byte("version: 1\ncredentialContexts:\n  - id: stale\n    provider: sdk\n"), 0o644)
	mustWriteFile(t, filepath.Join(configDir, "credentials.yaml"), []byte("ssoRegistrations:\n  stale:\n    clientId: stale\n"), 0o600)
	mustWriteFile(t, filepath.Join(configDir, "stale-subdir", "old.txt"), []byte("stale"), 0o644)
	mustWriteFile(t, filepath.Join(cacheDir, "types", "old.json"), []byte(`{"stale":true}`), 0o644)

	cmd := rootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"--config-dir", configDir, "--cache-dir", cacheDir, "--reset-config"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := out.String(); !strings.Contains(got, "reset config directory") || !strings.Contains(got, configDir) || !strings.Contains(got, cacheDir) {
		t.Fatalf("reset output = %q, want config/cache paths", got)
	}

	if _, err := os.Stat(filepath.Join(configDir, "stale-subdir")); !os.IsNotExist(err) {
		t.Fatalf("stale config subtree still exists or stat failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "types", "old.json")); !os.IsNotExist(err) {
		t.Fatalf("stale cache file still exists or stat failed: %v", err)
	}

	st, err := config.NewStore(configDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	gotConfig, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if want := config.DefaultConfig(); !reflect.DeepEqual(gotConfig, want) {
		t.Fatalf("config after reset\n got: %#v\nwant: %#v", gotConfig, want)
	}
	gotCreds, err := st.Creds.Load()
	if err != nil {
		t.Fatalf("Load creds: %v", err)
	}
	if !gotCreds.IsZero() {
		t.Fatalf("credentials after reset = %#v, want empty", gotCreds)
	}
	info, err := os.Stat(filepath.Join(configDir, "credentials.yaml"))
	if err != nil {
		t.Fatalf("stat credentials: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("credentials mode = %o, want 600", perm)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("ReadDir cache: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("cache dir entries after reset = %d, want empty", len(entries))
	}
}

func TestValidateResetRootRejectsUnsafePaths(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	unsafe := []string{"", string(filepath.Separator), cwd}
	if home, err := os.UserHomeDir(); err == nil {
		unsafe = append(unsafe, home)
	}
	for _, path := range unsafe {
		if got, err := validateResetRoot("test", path); err == nil {
			t.Fatalf("validateResetRoot(%q) = %q, nil error; want refusal", path, got)
		}
	}

	safe, err := validateResetRoot("test", filepath.Join(t.TempDir(), "a1s"))
	if err != nil {
		t.Fatalf("safe temp root rejected: %v", err)
	}
	if !filepath.IsAbs(safe) {
		t.Fatalf("safe root = %q, want absolute path", safe)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

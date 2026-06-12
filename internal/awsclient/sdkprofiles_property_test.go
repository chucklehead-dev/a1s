package awsclient

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// profileNameGen draws INI-safe profile names (the charset the AWS config
// format accepts without quoting); duplicates across draws are deliberate so
// the dedupe path is exercised.
func profileNameGen() hegel.TextGenerator {
	return hegel.Text().Alphabet("abcdefghij0123456789-_.").MinSize(1).MaxSize(8)
}

// TestDiscoverSDKProfiles_MergeOrderInvariant: for arbitrary profile name
// lists rendered into real config/credentials fixture files, discovery yields
// exactly the first-appearance dedupe of (config order, then credentials-only
// order) — no duplicates, no losses, no reordering — and section noise
// (sso-session/services) never leaks in.
func TestDiscoverSDKProfiles_MergeOrderInvariant(t *testing.T) {
	dir := t.TempDir()
	configFile := filepath.Join(dir, "config")
	credentialsFile := filepath.Join(dir, "credentials")

	hegel.Test(t, func(ht *hegel.T) {
		configNames := hegel.Draw(ht, hegel.Lists(profileNameGen()).MaxSize(6))
		credentialNames := hegel.Draw(ht, hegel.Lists(profileNameGen()).MaxSize(6))

		var cfg strings.Builder
		// Noise sections that must never surface as profiles.
		cfg.WriteString("[sso-session corp]\nsso_start_url = https://example.awsapps.com/start\n")
		cfg.WriteString("[services local]\n")
		for _, name := range configNames {
			cfg.WriteString("[profile " + name + "]\nregion = us-east-1\n")
		}
		var creds strings.Builder
		for _, name := range credentialNames {
			creds.WriteString("[" + name + "]\naws_access_key_id = AKIA0000000000EXAMPLE\naws_secret_access_key = fixture-secret\n")
		}
		if err := os.WriteFile(configFile, []byte(cfg.String()), 0o600); err != nil {
			ht.Fatal(err)
		}
		if err := os.WriteFile(credentialsFile, []byte(creds.String()), 0o600); err != nil {
			ht.Fatal(err)
		}

		got := profileNames(DiscoverSDKProfiles(context.Background(), configFile, credentialsFile))
		if len(got) == 0 {
			got = nil
		}

		// Independent expectation: first-appearance dedupe, config first.
		seen := map[string]struct{}{}
		var want []string
		for _, name := range append(append([]string{}, configNames...), credentialNames...) {
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			want = append(want, name)
		}
		if len(want) == 0 {
			want = nil
		}
		if !reflect.DeepEqual(got, want) {
			ht.Fatalf("discovered names = %v, want %v (config=%v credentials=%v)", got, want, configNames, credentialNames)
		}
	})
}

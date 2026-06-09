package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestFreshLaunchShowsCredentialsTable(t *testing.T) {
	m := newTestModel(t)
	m = step(m, resumeSessionMsg{})

	if m.state != screenContextTable {
		t.Fatalf("state = %v, want screenContextTable", m.state)
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none for credentials table", m.overlay)
	}
	if m.contextTable.kind != contextTableCredentials {
		t.Fatalf("context table kind = %v, want credentials", m.contextTable.kind)
	}

	m = step(m, tea.KeyPressMsg{Code: ':', Text: ":"})

	if m.overlay != overlayTypePalette {
		t.Fatalf("overlay after ':' = %v, want command palette", m.overlay)
	}
}

func TestLaunchWithCredentialsButNoScopesShowsScopeTable(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Credentials = []config.Credential{{
		ID:       "sdk",
		Alias:    "sdk",
		Provider: config.CredentialProviderSDKProfile,
	}}
	m := newModel(st, cfg, config.Creds{})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m = step(m, resumeSessionMsg{})

	if m.state != screenContextTable {
		t.Fatalf("state = %v, want screenContextTable", m.state)
	}
	if m.contextTable.kind != contextTableResources {
		t.Fatalf("context table kind = %v, want scopes", m.contextTable.kind)
	}
}

func TestValidStartURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://my-org.awsapps.com/start", true},
		{"https://x.awsapps.com/start#frag", true},
		{"http://my-org.awsapps.com/start", false},
		{"ftp://host/start", false},
		{"https://", false},
		{"my-org.awsapps.com/start", false},
		{"", false},
	}
	for _, c := range cases {
		if got := validStartURL(c.raw); got != c.want {
			t.Errorf("validStartURL(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}

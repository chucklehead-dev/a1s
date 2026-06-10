package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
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
	if m.contexts.Table.Kind != contexts.TableCredentials {
		t.Fatalf("context table kind = %v, want credentials", m.contexts.Table.Kind)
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
	if m.contexts.Table.Kind != contexts.TableResources {
		t.Fatalf("context table kind = %v, want scopes", m.contexts.Table.Kind)
	}
}

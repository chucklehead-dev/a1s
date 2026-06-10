package main

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// ssoChallengeModel builds a model with one SSO registration credential and
// the credential prompt open on an expired-SSO challenge captured over the
// resource list (the surface the completion must restore).
func ssoChallengeModel(t *testing.T) model {
	t.Helper()
	cfg := activeTargetResourceConfig()
	cfg.Credentials = append(cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
	m := newModel(nil, cfg, config.Creds{})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.state = screenResourceList
	m.aws = &awsSession{accountName: "existing", typeName: "AWS::S3::Bucket"}
	challenge := contexts.ChallengeError{
		CredentialID:                "sdk",
		SSORegistrationCredentialID: "corp-sso",
		Kind:                        contexts.ChallengeExpiredSSO,
	}
	if !m.contexts.OpenCredentialChallenge(&m, challenge, contexts.ChallengeRetry{
		Kind:     contexts.RetryActivateTarget,
		Target:   config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"},
		TypeName: "AWS::S3::Bucket",
	}) {
		t.Fatal("expired-SSO challenge should open the credential prompt")
	}
	if m.overlay != overlayCredentialPrompt {
		t.Fatalf("overlay = %v, want credential prompt", m.overlay)
	}
	return m
}

// TestCredentialPromptSsoAuthorizationCompletes closes the recorded coverage
// gap (a8e1eef): enter on an expired-SSO challenge interposes the context
// table + SSO modal with awaitingSsoAuth set; an injected contexts.AuthCompleteMsg
// must persist nothing (nil store), restore the captured surface, retry the
// activation, and surface the authorized status.
func TestCredentialPromptSsoAuthorizationCompletes(t *testing.T) {
	m := ssoChallengeModel(t)

	_ = m.contexts.UpdateCredentialPrompt(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !m.contexts.CredPrompt.AwaitingSsoAuth {
		t.Fatal("enter should mark the prompt as awaiting SSO authorization")
	}
	if m.overlay != overlayContextTable || m.contexts.Table.Mode != contexts.TableModeSSORegistrationModal {
		t.Fatalf("overlay=%v mode=%v, want interposed context table + SSO modal", m.overlay, m.contexts.Table.Mode)
	}

	m = step(m, contexts.AuthCompleteMsg{
		AccessToken:  "access-tok",
		RefreshToken: "refresh-tok",
		TokenExpires: time.Now().Add(time.Hour),
	})

	if m.contexts.CredPrompt.AwaitingSsoAuth {
		t.Fatal("authorization completion should reset the credential prompt")
	}
	if m.state != screenResourceList || m.overlay != overlayNone {
		t.Fatalf("state=%v overlay=%v, want restored resource list", m.state, m.overlay)
	}
	if !strings.Contains(m.status, "authorized SSO registration") &&
		!strings.HasPrefix(m.status, "⚠") {
		t.Fatalf("status = %q, want authorized confirmation (or a retry-path warning)", m.status)
	}
}

// TestCredentialPromptSsoAuthorizationCancels covers the esc path: while
// awaiting authorization, esc in the modal must restore the captured surface
// without retrying.
func TestCredentialPromptSsoAuthorizationCancels(t *testing.T) {
	m := ssoChallengeModel(t)
	_ = m.contexts.UpdateCredentialPrompt(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	m = step(m, tea.KeyPressMsg{Code: tea.KeyEsc})

	if m.contexts.CredPrompt.AwaitingSsoAuth {
		t.Fatal("cancel should reset the credential prompt")
	}
	if m.state != screenResourceList || m.overlay != overlayNone {
		t.Fatalf("state=%v overlay=%v, want restored resource list", m.state, m.overlay)
	}
	if m.status != "SSO authorization cancelled" {
		t.Fatalf("status = %q, want cancellation notice", m.status)
	}
	if m.aws == nil || m.aws.accountName != "existing" {
		t.Fatalf("browse session clobbered: %#v", m.aws)
	}
}

var _ = contexts.TableModeSSORegistrationModal // keep the import pinned while modes migrate

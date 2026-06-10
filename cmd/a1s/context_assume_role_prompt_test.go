package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableAssumeRolePromptTabAndShiftTabMoveFocus(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})

	if !m.contextTable.forms.assumeRole.Focused(contextAssumeRoleAliasField) {
		t.Fatal("assume-role prompt should start on alias")
	}
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyTab})
	if !m.contextTable.forms.assumeRole.Focused(contextAssumeRoleSourceField) {
		t.Fatal("tab should move focus to source credential")
	}
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Text: "shift+tab"})
	if !m.contextTable.forms.assumeRole.Focused(contextAssumeRoleAliasField) {
		t.Fatal("shift-tab should move focus back to alias")
	}
}

func TestContextTableAssumeRoleSubmitPersistsCredential(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleAliasField, "audit-admin")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceField, "sdk")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleRoleARNField, "arn:aws:iam::123456789012:role/Audit")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSessionNameField, "a1s-audit")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleDurationSecondsField, "1800")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleExternalIDField, "external")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleMFASerialField, "arn:aws:iam::123456789012:mfa/operator")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceIdentityField, "operator")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleTagsField, "project=a1s,env=prod")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleTransitiveTagKeysField, "project")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRolePolicyField, `{"Version":"2012-10-17","Statement":[]}`)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("assume-role credential creation should complete synchronously")
	}
	if m.contextTable.mode == contextTableModeAssumeRolePrompt {
		t.Fatal("assume-role prompt should close after create")
	}
	if !strings.Contains(m.status, "created assume-role credential audit-admin") {
		t.Fatalf("status = %q, want created assume-role credential", m.status)
	}
	cc, ok := m.contexts.Index.Credentials["audit-admin"]
	if !ok {
		t.Fatal("created credential context missing from context index")
	}
	if cc.Provider != config.CredentialProviderAssumeRole || cc.AssumeRole == nil {
		t.Fatalf("created credential context = %#v", cc)
	}
	if cc.AssumeRole.SourceCredentialID != "sdk" ||
		cc.AssumeRole.RoleARN != "arn:aws:iam::123456789012:role/Audit" ||
		cc.AssumeRole.SessionName != "a1s-audit" ||
		cc.AssumeRole.ExternalID != "external" ||
		cc.AssumeRole.SerialNumber != "arn:aws:iam::123456789012:mfa/operator" ||
		cc.AssumeRole.SourceIdentity != "operator" ||
		cc.AssumeRole.DurationSeconds != 1800 {
		t.Fatalf("created assume-role payload = %#v", cc.AssumeRole)
	}
	if got := cc.AssumeRole.Tags; len(got) != 2 || got[0] != (config.CredentialTag{Key: "project", Value: "a1s"}) || got[1] != (config.CredentialTag{Key: "env", Value: "prod"}) {
		t.Fatalf("tags = %#v", got)
	}
	if got := cc.AssumeRole.TransitiveTagKeys; len(got) != 1 || got[0] != "project" {
		t.Fatalf("transitive tag keys = %#v", got)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	created := stored.Credentials[len(stored.Credentials)-1]
	if created.ID != "audit-admin" || created.Alias != "audit-admin" || created.AssumeRole == nil || created.AssumeRole.SourceCredentialID != "sdk" {
		t.Fatalf("stored credential context = %#v", created)
	}
}

func TestContextTableAssumeRoleRejectsUnknownSourceCredential(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleAliasField, "audit-admin")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceField, "missing")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleRoleARNField, "arn:aws:iam::123456789012:role/Audit")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeAssumeRolePrompt {
		t.Fatal("assume-role prompt should stay open after validation error")
	}
	if !strings.Contains(m.status, "unknown source credential") {
		t.Fatalf("status = %q, want unknown source credential", m.status)
	}
	if got := len(m.cfg.Credentials); got != 1 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}

func TestContextTableAssumeRoleRejectsInvalidNestedDuration(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials, config.Credential{
		ID:       "first-assume",
		Alias:    "first-assume",
		Provider: config.CredentialProviderAssumeRole,
		AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: "sdk",
			RoleARN:            "arn:aws:iam::123456789012:role/First",
		},
	})
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleAliasField, "nested")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceField, "first-assume")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleRoleARNField, "arn:aws:iam::123456789012:role/Nested")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleDurationSecondsField, "7200")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeAssumeRolePrompt {
		t.Fatal("assume-role prompt should stay open after validation error")
	}
	if !strings.Contains(m.status, "durationSeconds cannot exceed 3600") {
		t.Fatalf("status = %q, want nested duration validation", m.status)
	}
	if got := len(m.cfg.Credentials); got != 2 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}

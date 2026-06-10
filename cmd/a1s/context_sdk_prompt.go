package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) sdkPromptSpec() contextFormPrompt {
	return contextFormPrompt{
		form:         &s.forms.sdk,
		title:        "Create SDK Credential",
		footer:       "enter create | tab switch | esc cancel",
		cancelStatus: "SDK credential creation cancelled",
		fields: []contextFormPromptField{
			{name: contextSDKAliasField, label: "Alias"},
			{name: contextSDKProfileField, label: "Profile"},
		},
		submit: s.submitSDKCredential,
	}
}

func (s *contextTableScreen) updateSDKPrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateFormPrompt(m, msg, s.sdkPromptSpec())
}

func (s *contextTableScreen) openSDKPrompt(m *model) tea.Cmd {
	if len(m.contextIssues) > 0 {
		m.status = "⚠ fix scope config before creating credentials"
		return nil
	}
	return s.openFormPrompt(m, contextTableModeSDKPrompt, &s.forms.sdk, contextSDKAliasField,
		contextPromptValue{name: contextSDKAliasField, value: ""},
		contextPromptValue{name: contextSDKProfileField, value: ""},
	)
}

func (s *contextTableScreen) submitSDKCredential(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.sdk.Value(contextSDKAliasField))
	if alias == "" {
		m.status = "⚠ credential alias is required"
		return nil
	}
	if credentialAliasExists(m.cfg, alias) {
		m.status = "⚠ credential alias already exists: " + alias
		return nil
	}
	id := newCredentialID(alias, m.cfg)
	credential := config.Credential{
		ID:       id,
		Alias:    alias,
		Provider: config.CredentialProviderSDKProfile,
	}
	if profile := strings.TrimSpace(s.forms.sdk.Value(contextSDKProfileField)); profile != "" {
		credential.SDKProfile = &config.SDKProfileCredentialProvider{Profile: profile}
	}
	m.cfg.Credentials = append(m.cfg.Credentials, credential)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:len(m.cfg.Credentials)-1]
		m.status = "⚠ could not create credential: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	s.forms.sdk.Blur()
	_ = s.open(m, contextTableCredentials)
	m.status = "created SDK credential " + alias
	return nil
}

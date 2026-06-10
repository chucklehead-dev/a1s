package main

import (
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) ssoPromptSpec() contextFormPrompt {
	return contextFormPrompt{
		form:         &s.forms.sso,
		title:        "Create SSO Registration Credential",
		footer:       "enter create | tab switch | esc cancel",
		cancelStatus: "SSO registration creation cancelled",
		fields: []contextFormPromptField{
			{name: contextSSOAliasField, label: "Alias"},
			{name: contextSSOStartURLField, label: "Start URL"},
			{name: contextSSORegionField, label: "Region"},
		},
		submit: s.submitSSOContext,
	}
}

func (s *contextTableScreen) updateSSOPrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateFormPrompt(m, msg, s.ssoPromptSpec())
}

func (s *contextTableScreen) openSSOPrompt(m *model) tea.Cmd {
	if len(m.contextIssues) > 0 {
		m.status = "⚠ fix scope config before creating SSO registration credentials"
		return nil
	}
	return s.openFormPrompt(m, contextTableModeSSOPrompt, &s.forms.sso, contextSSOAliasField,
		contextPromptValue{name: contextSSOAliasField, value: ""},
		contextPromptValue{name: contextSSOStartURLField, value: ""},
		contextPromptValue{name: contextSSORegionField, value: defaultRegions[0]},
	)
}

func (s *contextTableScreen) submitSSOContext(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.sso.Value(contextSSOAliasField))
	startURL := strings.TrimSpace(s.forms.sso.Value(contextSSOStartURLField))
	region := strings.TrimSpace(s.forms.sso.Value(contextSSORegionField))
	if alias == "" {
		m.status = "⚠ SSO registration alias is required"
		return nil
	}
	if credentialAliasExists(m.cfg, alias) {
		m.status = "⚠ credential alias already exists: " + alias
		return nil
	}
	if !validStartURL(startURL) {
		m.status = "⚠ SSO start URL must be https://…"
		return nil
	}
	if region == "" {
		m.status = "⚠ SSO region is required"
		return nil
	}
	id := newCredentialID(alias, m.cfg)
	credential := config.Credential{
		ID:       id,
		Alias:    alias,
		Provider: config.CredentialProviderSSORegistration,
		SSORegistration: &config.SSORegistrationCredentialProvider{
			StartURL: startURL,
			Region:   region,
		},
	}
	m.cfg.Credentials = append(m.cfg.Credentials, credential)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:len(m.cfg.Credentials)-1]
		m.status = "⚠ could not create SSO registration: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.forms.sso.Blur()
	_ = s.open(m, contextTableCredentials)
	m.status = "created SSO registration credential " + alias
	if cmd := s.openSSORegistrationModal(m, id); cmd != nil {
		return cmd
	}
	return s.registerAndAuthorizeSSORegistration(m)
}

func validStartURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

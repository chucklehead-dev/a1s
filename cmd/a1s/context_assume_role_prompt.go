package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) assumeRolePromptSpec() contextFormPrompt {
	return contextFormPrompt{
		form:         &s.forms.assumeRole,
		title:        "Create AssumeRole Credential",
		footer:       "enter create | tab switch | esc cancel",
		cancelStatus: "assume-role credential creation cancelled",
		fields: []contextFormPromptField{
			{name: contextAssumeRoleAliasField, label: "Alias"},
			{name: contextAssumeRoleSourceField, label: "Source Credential"},
			{name: contextAssumeRoleRoleARNField, label: "Role ARN"},
			{name: contextAssumeRoleSessionNameField, label: "Session Name"},
			{name: contextAssumeRoleDurationSecondsField, label: "Duration Seconds"},
			{name: contextAssumeRoleExternalIDField, label: "External ID"},
			{name: contextAssumeRoleMFASerialField, label: "MFA Serial"},
			{name: contextAssumeRoleSourceIdentityField, label: "Source Identity"},
			{name: contextAssumeRoleTagsField, label: "Tags"},
			{name: contextAssumeRoleTransitiveTagKeysField, label: "Transitive Tag Keys"},
			{name: contextAssumeRolePolicyField, label: "Policy"},
		},
		submit: s.submitAssumeRoleCredential,
	}
}

func (s *contextTableScreen) updateAssumeRolePrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateFormPrompt(m, msg, s.assumeRolePromptSpec())
}

func (s *contextTableScreen) openAssumeRolePrompt(m *model) tea.Cmd {
	if len(m.contextIssues) > 0 {
		m.status = "⚠ fix scope config before creating credentials"
		return nil
	}
	source, ok := firstAssumableCredential(m.cfg)
	if !ok {
		m.status = "⚠ create an AWS-resolving source credential before creating assume-role credentials"
		return nil
	}
	return s.openFormPrompt(m, contextTableModeAssumeRolePrompt, &s.forms.assumeRole, contextAssumeRoleAliasField,
		contextPromptValue{name: contextAssumeRoleAliasField, value: ""},
		contextPromptValue{name: contextAssumeRoleSourceField, value: firstNonEmpty(source.Alias, string(source.ID))},
		contextPromptValue{name: contextAssumeRoleRoleARNField, value: ""},
		contextPromptValue{name: contextAssumeRoleSessionNameField, value: ""},
		contextPromptValue{name: contextAssumeRoleDurationSecondsField, value: ""},
		contextPromptValue{name: contextAssumeRoleExternalIDField, value: ""},
		contextPromptValue{name: contextAssumeRoleMFASerialField, value: ""},
		contextPromptValue{name: contextAssumeRoleSourceIdentityField, value: ""},
		contextPromptValue{name: contextAssumeRoleTagsField, value: ""},
		contextPromptValue{name: contextAssumeRoleTransitiveTagKeysField, value: ""},
		contextPromptValue{name: contextAssumeRolePolicyField, value: ""},
	)
}

func firstAssumableCredential(cfg config.Config) (config.Credential, bool) {
	for _, credential := range cfg.Credentials {
		if credential.Provider == config.CredentialProviderSSORegistration {
			continue
		}
		return credential, true
	}
	return config.Credential{}, false
}

func (s *contextTableScreen) submitAssumeRoleCredential(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleAliasField))
	if alias == "" {
		m.status = "⚠ credential alias is required"
		return nil
	}
	if credentialAliasExists(m.cfg, alias) {
		m.status = "⚠ credential alias already exists: " + alias
		return nil
	}
	sourceValue := s.forms.assumeRole.Value(contextAssumeRoleSourceField)
	sourceID, _, ok := resolveCredential(m.cfg, sourceValue)
	if !ok {
		m.status = "⚠ unknown source credential: " + strings.TrimSpace(sourceValue)
		return nil
	}
	if source, ok := m.contextIndex.Credentials[sourceID]; ok && source.Provider == config.CredentialProviderSSORegistration {
		m.status = "⚠ SSO registration credentials cannot be assume-role sources"
		return nil
	}
	roleARN := strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleRoleARNField))
	if roleARN == "" {
		m.status = "⚠ role ARN is required"
		return nil
	}
	durationSeconds, ok := parseOptionalInt32(s.forms.assumeRole.Value(contextAssumeRoleDurationSecondsField))
	if !ok {
		m.status = "⚠ duration seconds must be a positive integer"
		return nil
	}
	tags, ok := parseCredentialTags(s.forms.assumeRole.Value(contextAssumeRoleTagsField))
	if !ok {
		m.status = "⚠ tags must be comma-separated key=value pairs"
		return nil
	}
	credential := config.Credential{
		ID:       newCredentialID(alias, m.cfg),
		Alias:    alias,
		Provider: config.CredentialProviderAssumeRole,
		AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: sourceID,
			RoleARN:            roleARN,
			SessionName:        strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleSessionNameField)),
			ExternalID:         strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleExternalIDField)),
			Policy:             strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRolePolicyField)),
			SourceIdentity:     strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleSourceIdentityField)),
			SerialNumber:       strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleMFASerialField)),
			Tags:               tags,
			TransitiveTagKeys:  splitCSV(s.forms.assumeRole.Value(contextAssumeRoleTransitiveTagKeysField)),
			DurationSeconds:    durationSeconds,
		},
	}
	m.cfg.Credentials = append(m.cfg.Credentials, credential)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:len(m.cfg.Credentials)-1]
		m.status = "⚠ could not create credential: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	s.forms.assumeRole.Blur()
	_ = s.open(m, contextTableCredentials)
	m.status = "created assume-role credential " + alias
	return nil
}

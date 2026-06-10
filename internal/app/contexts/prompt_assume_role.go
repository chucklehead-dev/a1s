package contexts

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (c *Component) assumeRolePromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.AssumeRole,
		title:        "Create AssumeRole Credential",
		footer:       "enter create | tab switch | esc cancel",
		cancelStatus: "assume-role credential creation cancelled",
		fields: []formPromptField{
			{name: AssumeRoleAliasField, label: "Alias"},
			{name: AssumeRoleSourceField, label: "Source Credential"},
			{name: AssumeRoleRoleARNField, label: "Role ARN"},
			{name: AssumeRoleSessionNameField, label: "Session Name"},
			{name: AssumeRoleDurationSecondsField, label: "Duration Seconds"},
			{name: AssumeRoleExternalIDField, label: "External ID"},
			{name: AssumeRoleMFASerialField, label: "MFA Serial"},
			{name: AssumeRoleSourceIdentityField, label: "Source Identity"},
			{name: AssumeRoleTagsField, label: "Tags"},
			{name: AssumeRoleTransitiveTagKeysField, label: "Transitive Tag Keys"},
			{name: AssumeRolePolicyField, label: "Policy"},
		},
		submit: c.submitAssumeRoleCredential,
	}
}

func (c *Component) updateAssumeRolePrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.assumeRolePromptSpec())
}

func (c *Component) openAssumeRolePrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 {
		h.SetStatus("⚠ fix scope config before creating credentials")
		return nil
	}
	source, ok := firstAssumableCredential((*h.Config()))
	if !ok {
		h.SetStatus("⚠ create an AWS-resolving source credential before creating assume-role credentials")
		return nil
	}
	return c.openFormPrompt(h, TableModeAssumeRolePrompt, &s.Forms.AssumeRole, AssumeRoleAliasField,
		promptValue{name: AssumeRoleAliasField, value: ""},
		promptValue{name: AssumeRoleSourceField, value: firstNonEmpty(source.Alias, string(source.ID))},
		promptValue{name: AssumeRoleRoleARNField, value: ""},
		promptValue{name: AssumeRoleSessionNameField, value: ""},
		promptValue{name: AssumeRoleDurationSecondsField, value: ""},
		promptValue{name: AssumeRoleExternalIDField, value: ""},
		promptValue{name: AssumeRoleMFASerialField, value: ""},
		promptValue{name: AssumeRoleSourceIdentityField, value: ""},
		promptValue{name: AssumeRoleTagsField, value: ""},
		promptValue{name: AssumeRoleTransitiveTagKeysField, value: ""},
		promptValue{name: AssumeRolePolicyField, value: ""},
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

func (c *Component) submitAssumeRoleCredential(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	alias := strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRoleAliasField))
	if alias == "" {
		h.SetStatus("⚠ credential alias is required")
		return nil
	}
	if CredentialAliasExists((*h.Config()), alias) {
		h.SetStatus("⚠ credential alias already exists: " + alias)
		return nil
	}
	sourceValue := s.Forms.AssumeRole.Value(AssumeRoleSourceField)
	sourceID, _, ok := ResolveCredentialToken((*h.Config()), sourceValue)
	if !ok {
		h.SetStatus("⚠ unknown source credential: " + strings.TrimSpace(sourceValue))
		return nil
	}
	if source, ok := c.Index.Credentials[sourceID]; ok && source.Provider == config.CredentialProviderSSORegistration {
		h.SetStatus("⚠ SSO registration credentials cannot be assume-role sources")
		return nil
	}
	roleARN := strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRoleRoleARNField))
	if roleARN == "" {
		h.SetStatus("⚠ role ARN is required")
		return nil
	}
	durationSeconds, ok := ParseOptionalInt32(s.Forms.AssumeRole.Value(AssumeRoleDurationSecondsField))
	if !ok {
		h.SetStatus("⚠ duration seconds must be a positive integer")
		return nil
	}
	tags, ok := ParseCredentialTags(s.Forms.AssumeRole.Value(AssumeRoleTagsField))
	if !ok {
		h.SetStatus("⚠ tags must be comma-separated key=value pairs")
		return nil
	}
	credential := config.Credential{
		ID:       NewCredentialID(alias, (*h.Config())),
		Alias:    alias,
		Provider: config.CredentialProviderAssumeRole,
		AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: sourceID,
			RoleARN:            roleARN,
			SessionName:        strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRoleSessionNameField)),
			ExternalID:         strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRoleExternalIDField)),
			Policy:             strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRolePolicyField)),
			SourceIdentity:     strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRoleSourceIdentityField)),
			SerialNumber:       strings.TrimSpace(s.Forms.AssumeRole.Value(AssumeRoleMFASerialField)),
			Tags:               tags,
			TransitiveTagKeys:  SplitCSV(s.Forms.AssumeRole.Value(AssumeRoleTransitiveTagKeysField)),
			DurationSeconds:    durationSeconds,
		},
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		cfg.Credentials = append(cfg.Credentials, credential)
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create credential: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	s.Forms.AssumeRole.Blur()
	_ = c.open(h, TableCredentials)
	h.SetStatus("created assume-role credential " + alias)
	return nil
}

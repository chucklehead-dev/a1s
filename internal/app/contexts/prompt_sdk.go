package contexts

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (c *Component) sdkPromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.SDK,
		title:        "Create SDK Credential",
		footer:       "enter create | tab switch | esc cancel",
		cancelStatus: "SDK credential creation cancelled",
		// Manual entry is reached from the profile picker ('m'); esc returns
		// there rather than to the base table.
		cancelMode: TableModeSDKProfilePicker,
		fields: []formPromptField{
			{name: SDKAliasField, label: "Alias"},
			{name: SDKProfileField, label: "Profile"},
		},
		submit: c.submitSDKCredential,
	}
}

func (c *Component) updateSDKPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.sdkPromptSpec())
}

func (c *Component) openSDKPrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 {
		h.SetStatus("⚠ fix scope config before creating credentials")
		return nil
	}
	return c.openFormPrompt(h, TableModeSDKPrompt, &s.Forms.SDK, SDKAliasField,
		promptValue{name: SDKAliasField, value: ""},
		promptValue{name: SDKProfileField, value: ""},
	)
}

func (c *Component) submitSDKCredential(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	alias := strings.TrimSpace(s.Forms.SDK.Value(SDKAliasField))
	if alias == "" {
		h.SetStatus("⚠ credential alias is required")
		return nil
	}
	if CredentialAliasExists((*h.Config()), alias) {
		h.SetStatus("⚠ credential alias already exists: " + alias)
		return nil
	}
	id := NewCredentialID(alias, (*h.Config()))
	credential := config.Credential{
		ID:       id,
		Alias:    alias,
		Provider: config.CredentialProviderSDKProfile,
	}
	if profile := strings.TrimSpace(s.Forms.SDK.Value(SDKProfileField)); profile != "" {
		credential.SDKProfile = &config.SDKProfileCredentialProvider{Profile: profile}
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		cfg.Credentials = append(cfg.Credentials, credential)
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create credential: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	s.Forms.SDK.Blur()
	_ = c.open(h, TableCredentials)
	h.SetStatus("created SDK credential " + alias)
	return nil
}

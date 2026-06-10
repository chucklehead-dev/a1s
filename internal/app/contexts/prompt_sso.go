package contexts

import (
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (c *Component) ssoPromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.SSO,
		title:        "Create SSO Registration Credential",
		footer:       "enter create | tab switch | esc cancel",
		cancelStatus: "SSO registration creation cancelled",
		fields: []formPromptField{
			{name: SSOAliasField, label: "Alias"},
			{name: SSOStartURLField, label: "Start URL"},
			{name: SSORegionField, label: "Region"},
		},
		submit: c.submitSSOContext,
	}
}

func (c *Component) updateSSOPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.ssoPromptSpec())
}

func (c *Component) openSSOPrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 {
		h.SetStatus("⚠ fix scope config before creating SSO registration credentials")
		return nil
	}
	return c.openFormPrompt(h, TableModeSSOPrompt, &s.Forms.SSO, SSOAliasField,
		promptValue{name: SSOAliasField, value: ""},
		promptValue{name: SSOStartURLField, value: ""},
		promptValue{name: SSORegionField, value: DefaultRegions[0]},
	)
}

func (c *Component) submitSSOContext(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	alias := strings.TrimSpace(s.Forms.SSO.Value(SSOAliasField))
	startURL := strings.TrimSpace(s.Forms.SSO.Value(SSOStartURLField))
	region := strings.TrimSpace(s.Forms.SSO.Value(SSORegionField))
	if alias == "" {
		h.SetStatus("⚠ SSO registration alias is required")
		return nil
	}
	if CredentialAliasExists((*h.Config()), alias) {
		h.SetStatus("⚠ credential alias already exists: " + alias)
		return nil
	}
	if !validStartURL(startURL) {
		h.SetStatus("⚠ SSO start URL must be https://…")
		return nil
	}
	if region == "" {
		h.SetStatus("⚠ SSO region is required")
		return nil
	}
	id := NewCredentialID(alias, (*h.Config()))
	credential := config.Credential{
		ID:       id,
		Alias:    alias,
		Provider: config.CredentialProviderSSORegistration,
		SSORegistration: &config.SSORegistrationCredentialProvider{
			StartURL: startURL,
			Region:   region,
		},
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		cfg.Credentials = append(cfg.Credentials, credential)
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create SSO registration: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Forms.SSO.Blur()
	_ = c.open(h, TableCredentials)
	h.SetStatus("created SSO registration credential " + alias)
	if cmd := c.OpenSSORegistrationModal(h, id); cmd != nil {
		return cmd
	}
	return c.RegisterAndAuthorizeSSORegistration(h)
}

func validStartURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

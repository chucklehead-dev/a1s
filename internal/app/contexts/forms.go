package contexts

import (
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

const (
	GroupAliasField = "group.alias"

	SDKAliasField   = "sdk.alias"
	SDKProfileField = "sdk.profile"

	AssumeRoleAliasField             = "assume_role.alias"
	AssumeRoleSourceField            = "assume_role.source"
	AssumeRoleRoleARNField           = "assume_role.role_arn"
	AssumeRoleSessionNameField       = "assume_role.session_name"
	AssumeRoleDurationSecondsField   = "assume_role.duration_seconds"
	AssumeRoleExternalIDField        = "assume_role.external_id"
	AssumeRoleMFASerialField         = "assume_role.mfa_serial"
	AssumeRoleSourceIdentityField    = "assume_role.source_identity"
	AssumeRoleTagsField              = "assume_role.tags"
	AssumeRoleTransitiveTagKeysField = "assume_role.transitive_tag_keys"
	AssumeRolePolicyField            = "assume_role.policy"

	SSOAliasField    = "sso.alias"
	SSOStartURLField = "sso.start_url"
	SSORegionField   = "sso.region"

	RenameAliasField = "rename.alias"

	AliasTokenField = "alias.token"
	AliasTypeField  = "alias.type"
)

type TableForms struct {
	Group      form.Model
	SDK        form.Model
	AssumeRole form.Model
	SSO        form.Model
	Rename     form.Model
	Alias      form.Model
}

type formPrompt struct {
	form         *form.Model
	title        string
	footer       string
	cancelStatus string
	// cancelMode is the mode esc returns to; the zero value is
	// TableModeTable, which every top-level prompt wants. Nested prompts
	// (the SSO role alias rename) return to their parent mode instead.
	cancelMode TableMode
	// onCancel runs prompt-specific cleanup on esc (clearing staged state),
	// after the form blurs and before the cancel status is set.
	onCancel func()
	fields   []formPromptField
	submit   func(Host) tea.Cmd
}

type formPromptField struct {
	name  string
	label string
}

type promptValue struct {
	name  string
	value string
}

func newTableForms() TableForms {
	return TableForms{
		Group: form.New([]form.FieldSpec{
			{Name: GroupAliasField, Placeholder: "group-alias"},
		}),
		SDK: form.New([]form.FieldSpec{
			{Name: SDKAliasField, Placeholder: "credential-alias"},
			{Name: SDKProfileField, Placeholder: "optional-profile"},
		}),
		AssumeRole: form.New([]form.FieldSpec{
			{Name: AssumeRoleAliasField, Placeholder: "credential-alias"},
			{Name: AssumeRoleSourceField, Placeholder: "source-credential-alias-or-id"},
			{Name: AssumeRoleRoleARNField, Placeholder: "arn:aws:iam::123456789012:role/Admin"},
			{Name: AssumeRoleSessionNameField, Placeholder: "optional-session-name"},
			{Name: AssumeRoleDurationSecondsField, Placeholder: "optional-duration-seconds"},
			{Name: AssumeRoleExternalIDField, Placeholder: "optional-external-id"},
			{Name: AssumeRoleMFASerialField, Placeholder: "optional-mfa-serial"},
			{Name: AssumeRoleSourceIdentityField, Placeholder: "optional-source-identity"},
			{Name: AssumeRoleTagsField, Placeholder: "key=value,key2=value2"},
			{Name: AssumeRoleTransitiveTagKeysField, Placeholder: "tag-key,tag-key2"},
			{Name: AssumeRolePolicyField, Placeholder: "optional-inline-policy-json"},
		}),
		SSO: form.New([]form.FieldSpec{
			{Name: SSOAliasField, Placeholder: "sso-alias"},
			{Name: SSOStartURLField, Placeholder: "https://my-org.awsapps.com/start"},
			{Name: SSORegionField, Placeholder: "us-east-1"},
		}),
		Rename: form.New([]form.FieldSpec{
			{Name: RenameAliasField, Placeholder: "new-alias"},
		}),
		Alias: form.New([]form.FieldSpec{
			{Name: AliasTokenField, Placeholder: "alias"},
			{Name: AliasTypeField, Placeholder: "AWS::Service::Resource"},
		}),
	}
}

func (f *TableForms) setWidth(width int) {
	f.Group.SetWidth(width)
	f.SDK.SetWidth(width)
	f.AssumeRole.SetWidth(width)
	f.SSO.SetWidth(width)
	f.Rename.SetWidth(width)
	f.Alias.SetWidth(width)
}

func (f *TableForms) reset() {
	f.Group.Blur()
	f.Group.SetValue(GroupAliasField, "")

	f.SDK.Blur()
	f.SDK.SetValue(SDKAliasField, "")
	f.SDK.SetValue(SDKProfileField, "")

	f.AssumeRole.Blur()
	f.AssumeRole.SetValue(AssumeRoleAliasField, "")
	f.AssumeRole.SetValue(AssumeRoleSourceField, "")
	f.AssumeRole.SetValue(AssumeRoleRoleARNField, "")
	f.AssumeRole.SetValue(AssumeRoleSessionNameField, "")
	f.AssumeRole.SetValue(AssumeRoleDurationSecondsField, "")
	f.AssumeRole.SetValue(AssumeRoleExternalIDField, "")
	f.AssumeRole.SetValue(AssumeRoleMFASerialField, "")
	f.AssumeRole.SetValue(AssumeRoleSourceIdentityField, "")
	f.AssumeRole.SetValue(AssumeRoleTagsField, "")
	f.AssumeRole.SetValue(AssumeRoleTransitiveTagKeysField, "")
	f.AssumeRole.SetValue(AssumeRolePolicyField, "")

	f.SSO.Blur()
	f.SSO.SetValue(SSOAliasField, "")
	f.SSO.SetValue(SSOStartURLField, "")
	f.SSO.SetValue(SSORegionField, "")

	f.Rename.Blur()
	f.Rename.SetValue(RenameAliasField, "")

	f.Alias.Blur()
	f.Alias.SetValue(AliasTokenField, "")
	f.Alias.SetValue(AliasTypeField, "")
}

// TableTextEntryFocused reports whether the active table mode is capturing
// text input (the registry's global-key gate reads it).
func (c *Component) TableTextEntryFocused() bool {
	if e, ok := modeRegistry[c.Table.Mode]; ok && e.TextEntry != nil {
		return e.TextEntry(c)
	}
	// The types table runs in the base mode (no mode-registry entry) but still
	// owns an inline `/` filter; report its focus so global single-char keys are
	// suppressed while typing a query.
	if c.Table.Kind == TableTypes && c.InBaseMode() && c.Table.TypeFilter.Active() {
		return true
	}
	return false
}

func (c *Component) updateRegionScopePrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateRegionScopeFlow(h, msg)
}

func (c *Component) openRegionScopePrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	return c.openResourceCredentialSelect(h)
}

func (c *Component) updateFormPrompt(h Host, msg tea.Msg, prompt formPrompt) tea.Cmd {
	s := &c.Table
	_ = s
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "tab":
			return prompt.form.FocusNext(1)
		case "shift+tab":
			return prompt.form.FocusNext(-1)
		case "enter":
			return prompt.submit(h)
		case "esc":
			s.Mode = prompt.cancelMode
			prompt.form.Blur()
			if prompt.onCancel != nil {
				prompt.onCancel()
			}
			h.SetStatus(prompt.cancelStatus)
			return nil
		}
	}
	return prompt.form.Update(msg)
}

func (c *Component) openFormPrompt(h Host, mode TableMode, f *form.Model, focus string, values ...promptValue) tea.Cmd {
	s := &c.Table
	_ = s
	s.Mode = mode
	f.Blur()
	for _, value := range values {
		f.SetValue(value.name, value.value)
	}
	h.SetStatus("")
	return f.Focus(focus)
}

// promptView renders the active mode's modal body (framed); table mode — the
// only mode without a registry entry — renders the underlying table instead.
func (c *Component) promptView(h Host) (string, bool) {
	s := &c.Table
	_ = s
	e, ok := modeRegistry[c.Table.Mode]
	if !ok || e.PromptView == nil {
		return "", false
	}
	return tuimodal.Framed(e.PromptView(c, h), c.Table.w, c.Table.h, c.Session.Styles.TableBorder), true
}

func (c *Component) ssoAccountRolesPromptView(_ Host) string {
	s := &c.Table
	_ = s
	if s.SSORoleFlow.Load.Active() && len(s.SSORoleFlow.Rows) == 0 {
		return c.Session.Styles.Dim.Render("loading account/role combinations…")
	}
	if s.SSORoleFlow.Err != "" && len(s.SSORoleFlow.Rows) == 0 {
		return c.Session.Styles.Err.Render("⚠ could not load account/role combinations:\n\n" + s.SSORoleFlow.Err)
	}
	if len(s.SSORoleFlow.Rows) == 0 {
		return c.Session.Styles.Dim.Render("no account/role combinations available")
	}
	title := "Create SSO Role Credentials"
	if q := s.SSORoleFlow.Filter.Query(); q != "" {
		title += " [/" + q + "]"
	}
	lines := []string{
		c.Session.Styles.Accent.Render(title),
	}
	if s.SSORoleFlow.Load.Active() {
		lines = append(lines, c.Session.Styles.Dim.Render("refreshing account/role combinations..."))
	}
	if s.SSORoleFlow.Filter.Active() {
		lines = append(lines, c.Session.Styles.Dim.Render(s.SSORoleFlow.Filter.promptLine()))
	}
	lines = append(lines, "", s.SSORoleFlow.Tbl.View())
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (c *Component) sdkProfilePickerPromptView(_ Host) string {
	s := &c.Table
	_ = s
	f := &s.SDKProfileFlow
	if f.Load.Active() && len(f.Rows) == 0 {
		return c.Session.Styles.Dim.Render("discovering shared-config profiles…")
	}
	if len(f.Rows) == 0 {
		// Discovery found nothing: the manual form is the fallback path.
		return c.Session.Styles.Dim.Render("no shared-config profiles found\n\npress m to enter a profile manually")
	}
	title := "Create SDK Profile Credentials"
	if q := f.Filter.Query(); q != "" {
		title += " [/" + q + "]"
	}
	lines := []string{
		c.Session.Styles.Accent.Render(title),
	}
	if f.Load.Active() {
		lines = append(lines, c.Session.Styles.Dim.Render("refreshing shared-config profiles..."))
	}
	if f.Filter.Active() {
		lines = append(lines, c.Session.Styles.Dim.Render(f.Filter.promptLine()))
	}
	lines = append(lines, "", f.Tbl.View())
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (c *Component) formPromptView(prompt formPrompt) string {
	lines := []string{c.Session.Styles.Accent.Render(prompt.title)}
	for _, field := range prompt.fields {
		lines = append(lines,
			"",
			c.Session.Styles.Dim.Render(field.label),
			prompt.form.InputView(field.name),
		)
	}
	lines = append(lines, "", c.Session.Styles.Dim.Render(prompt.footer))
	return strings.Join(lines, "\n")
}

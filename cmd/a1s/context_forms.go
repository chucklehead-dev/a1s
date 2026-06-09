package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

const (
	contextGroupAliasField = "group.alias"

	contextSDKAliasField   = "sdk.alias"
	contextSDKProfileField = "sdk.profile"

	contextAssumeRoleAliasField             = "assume_role.alias"
	contextAssumeRoleSourceField            = "assume_role.source"
	contextAssumeRoleRoleARNField           = "assume_role.role_arn"
	contextAssumeRoleSessionNameField       = "assume_role.session_name"
	contextAssumeRoleDurationSecondsField   = "assume_role.duration_seconds"
	contextAssumeRoleExternalIDField        = "assume_role.external_id"
	contextAssumeRoleMFASerialField         = "assume_role.mfa_serial"
	contextAssumeRoleSourceIdentityField    = "assume_role.source_identity"
	contextAssumeRoleTagsField              = "assume_role.tags"
	contextAssumeRoleTransitiveTagKeysField = "assume_role.transitive_tag_keys"
	contextAssumeRolePolicyField            = "assume_role.policy"

	contextSSOAliasField    = "sso.alias"
	contextSSOStartURLField = "sso.start_url"
	contextSSORegionField   = "sso.region"

	contextRenameAliasField = "rename.alias"
)

type contextTableForms struct {
	group      form.Model
	sdk        form.Model
	assumeRole form.Model
	sso        form.Model
	rename     form.Model
}

type contextFormPrompt struct {
	form         *form.Model
	title        string
	footer       string
	cancelStatus string
	fields       []contextFormPromptField
	submit       func(*model) tea.Cmd
}

type contextFormPromptField struct {
	name  string
	label string
}

type contextPromptValue struct {
	name  string
	value string
}

func newContextTableForms() contextTableForms {
	return contextTableForms{
		group: form.New([]form.FieldSpec{
			{Name: contextGroupAliasField, Placeholder: "group-alias"},
		}),
		sdk: form.New([]form.FieldSpec{
			{Name: contextSDKAliasField, Placeholder: "credential-alias"},
			{Name: contextSDKProfileField, Placeholder: "optional-profile"},
		}),
		assumeRole: form.New([]form.FieldSpec{
			{Name: contextAssumeRoleAliasField, Placeholder: "credential-alias"},
			{Name: contextAssumeRoleSourceField, Placeholder: "source-credential-alias-or-id"},
			{Name: contextAssumeRoleRoleARNField, Placeholder: "arn:aws:iam::123456789012:role/Admin"},
			{Name: contextAssumeRoleSessionNameField, Placeholder: "optional-session-name"},
			{Name: contextAssumeRoleDurationSecondsField, Placeholder: "optional-duration-seconds"},
			{Name: contextAssumeRoleExternalIDField, Placeholder: "optional-external-id"},
			{Name: contextAssumeRoleMFASerialField, Placeholder: "optional-mfa-serial"},
			{Name: contextAssumeRoleSourceIdentityField, Placeholder: "optional-source-identity"},
			{Name: contextAssumeRoleTagsField, Placeholder: "key=value,key2=value2"},
			{Name: contextAssumeRoleTransitiveTagKeysField, Placeholder: "tag-key,tag-key2"},
			{Name: contextAssumeRolePolicyField, Placeholder: "optional-inline-policy-json"},
		}),
		sso: form.New([]form.FieldSpec{
			{Name: contextSSOAliasField, Placeholder: "sso-alias"},
			{Name: contextSSOStartURLField, Placeholder: "https://my-org.awsapps.com/start"},
			{Name: contextSSORegionField, Placeholder: "us-east-1"},
		}),
		rename: form.New([]form.FieldSpec{
			{Name: contextRenameAliasField, Placeholder: "new-alias"},
		}),
	}
}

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

func (f *contextTableForms) setWidth(width int) {
	f.group.SetWidth(width)
	f.sdk.SetWidth(width)
	f.assumeRole.SetWidth(width)
	f.sso.SetWidth(width)
	f.rename.SetWidth(width)
}

func (f *contextTableForms) reset() {
	f.group.Blur()
	f.group.SetValue(contextGroupAliasField, "")

	f.sdk.Blur()
	f.sdk.SetValue(contextSDKAliasField, "")
	f.sdk.SetValue(contextSDKProfileField, "")

	f.assumeRole.Blur()
	f.assumeRole.SetValue(contextAssumeRoleAliasField, "")
	f.assumeRole.SetValue(contextAssumeRoleSourceField, "")
	f.assumeRole.SetValue(contextAssumeRoleRoleARNField, "")
	f.assumeRole.SetValue(contextAssumeRoleSessionNameField, "")
	f.assumeRole.SetValue(contextAssumeRoleDurationSecondsField, "")
	f.assumeRole.SetValue(contextAssumeRoleExternalIDField, "")
	f.assumeRole.SetValue(contextAssumeRoleMFASerialField, "")
	f.assumeRole.SetValue(contextAssumeRoleSourceIdentityField, "")
	f.assumeRole.SetValue(contextAssumeRoleTagsField, "")
	f.assumeRole.SetValue(contextAssumeRoleTransitiveTagKeysField, "")
	f.assumeRole.SetValue(contextAssumeRolePolicyField, "")

	f.sso.Blur()
	f.sso.SetValue(contextSSOAliasField, "")
	f.sso.SetValue(contextSSOStartURLField, "")
	f.sso.SetValue(contextSSORegionField, "")

	f.rename.Blur()
	f.rename.SetValue(contextRenameAliasField, "")
}

func (s *contextTableScreen) textEntryFocused() bool {
	switch s.mode {
	case contextTableModeGroupPrompt:
		return s.forms.group.AnyFocused()
	case contextTableModeSDKPrompt:
		return s.forms.sdk.AnyFocused()
	case contextTableModeAssumeRolePrompt:
		return s.forms.assumeRole.AnyFocused()
	case contextTableModeSSOPrompt:
		return s.forms.sso.AnyFocused()
	case contextTableModeRenamePrompt, contextTableModeA1SSOAliasPrompt:
		return s.forms.rename.AnyFocused()
	default:
		return false
	}
}

func (s *contextTableScreen) updateRegionScopePrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateRegionScopeFlow(m, msg)
}

func (s *contextTableScreen) openRegionScopePrompt(m *model) tea.Cmd {
	return s.openResourceCredentialSelect(m)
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

func (s *contextTableScreen) updateFormPrompt(m *model, msg tea.Msg, prompt contextFormPrompt) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "tab":
			return prompt.form.FocusNext(1)
		case "shift+tab":
			return prompt.form.FocusNext(-1)
		case "enter":
			return prompt.submit(m)
		case "esc":
			s.mode = contextTableModeTable
			prompt.form.Blur()
			m.status = prompt.cancelStatus
			return nil
		}
	}
	return prompt.form.Update(msg)
}

func (s *contextTableScreen) openFormPrompt(m *model, mode contextTableMode, f *form.Model, focus string, values ...contextPromptValue) tea.Cmd {
	s.mode = mode
	f.Blur()
	for _, value := range values {
		f.SetValue(value.name, value.value)
	}
	m.status = ""
	return f.Focus(focus)
}

func (s *contextTableScreen) updateGroupPrompt(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return s.submitGroup(m)
		case "esc":
			s.mode = contextTableModeTable
			s.groupIDs = nil
			s.forms.group.Blur()
			m.status = "group creation cancelled"
			return nil
		}
	}
	return s.forms.group.Update(msg)
}

func (s *contextTableScreen) openGroupPrompt(m *model) tea.Cmd {
	ids := s.selectedRegionScopeIDs()
	if len(ids) == 0 {
		m.status = "⚠ mark or select region scopes to group"
		return nil
	}
	if len(m.contextIssues) > 0 {
		m.status = "⚠ fix scope config before creating groups"
		return nil
	}
	s.mode = contextTableModeGroupPrompt
	s.groupIDs = ids
	s.forms.group.SetValue(contextGroupAliasField, "")
	m.status = ""
	return s.forms.group.Focus(contextGroupAliasField)
}

func (s *contextTableScreen) openRenamePrompt(m *model) tea.Cmd {
	cursor := s.tbl.Cursor()
	if cursor < 0 {
		return nil
	}
	s.renameTarget = config.ScopeRef{}
	s.renameCredID = ""
	current := ""
	switch s.kind {
	case contextTableCredentials:
		if cursor >= len(m.cfg.Credentials) {
			return nil
		}
		credential := m.cfg.Credentials[cursor]
		s.renameCredID = credential.ID
		current = firstNonEmpty(credential.Alias, string(credential.ID))
	case contextTableResources:
		if cursor >= len(s.target) {
			return nil
		}
		s.renameTarget = s.target[cursor]
		current = targetAliasFromConfig(m.cfg, s.renameTarget)
	default:
		return nil
	}
	s.mode = contextTableModeRenamePrompt
	s.forms.rename.SetValue(contextRenameAliasField, current)
	m.status = ""
	return s.forms.rename.Focus(contextRenameAliasField)
}

func (s *contextTableScreen) updateRenamePrompt(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return s.submitRename(m)
		case "esc":
			s.mode = contextTableModeTable
			s.forms.rename.Blur()
			m.status = "rename cancelled"
			return nil
		}
	}
	return s.forms.rename.Update(msg)
}

func (s *contextTableScreen) promptView(m *model) (string, bool) {
	modal := func(raw string) (string, bool) {
		return framedModal(raw, s.w, s.h), true
	}
	if s.mode == contextTableModeDeletePrompt {
		return modal(s.deletePromptView())
	}
	if s.mode == contextTableModeAssumeRolePrompt {
		return modal(formPromptView(s.assumeRolePromptSpec()))
	}
	if s.mode.resourceContextFlow() {
		return modal(s.resourceContextFlowView(m))
	}
	if s.mode == contextTableModeA1SSSOAccountRoles {
		if s.a1sLoad.Active() && len(s.a1sRows) == 0 {
			return modal(dimStyle.Render("loading account/role combinations…"))
		}
		if s.a1sErr != "" && len(s.a1sRows) == 0 {
			return modal(errStyle.Render("⚠ could not load account/role combinations:\n\n" + s.a1sErr))
		}
		if len(s.a1sRows) == 0 {
			return modal(dimStyle.Render("no account/role combinations available"))
		}
		lines := []string{
			accentStyle.Render("Create SSO Role Credentials"),
		}
		if s.a1sLoad.Active() {
			lines = append(lines, dimStyle.Render("refreshing account/role combinations..."))
		}
		lines = append(lines, "", s.a1sTbl.View())
		return modal(lipgloss.JoinVertical(lipgloss.Left, lines...))
	}
	if s.mode == contextTableModeA1SSOAliasPrompt {
		return modal(strings.Join([]string{
			accentStyle.Render("Rename SSO Role Alias"),
			"",
			dimStyle.Render("Alias"),
			s.forms.rename.InputView(contextRenameAliasField),
			"",
			dimStyle.Render("enter save | esc cancel"),
		}, "\n"))
	}
	if s.mode == contextTableModeSSORegistrationModal {
		return modal(s.ssoRegistrationModalView(m))
	}
	if s.mode == contextTableModeRenamePrompt {
		return modal(strings.Join([]string{
			accentStyle.Render("Rename Scope Alias"),
			"",
			dimStyle.Render("Alias"),
			s.forms.rename.InputView(contextRenameAliasField),
			"",
			dimStyle.Render("enter save | esc cancel"),
		}, "\n"))
	}
	if s.mode == contextTableModeSSOPrompt {
		return modal(formPromptView(s.ssoPromptSpec()))
	}
	if s.mode == contextTableModeSDKPrompt {
		return modal(formPromptView(s.sdkPromptSpec()))
	}
	if s.mode == contextTableModeGroupPrompt {
		return modal(strings.Join([]string{
			accentStyle.Render("Create Group Scope"),
			"",
			dimStyle.Render("Members"),
			strings.Join(resourceContextAliases(m, s.groupIDs), ", "),
			"",
			dimStyle.Render("Alias"),
			s.forms.group.InputView(contextGroupAliasField),
			"",
			dimStyle.Render("enter create | esc cancel"),
		}, "\n"))
	}
	return "", false
}

func formPromptView(prompt contextFormPrompt) string {
	lines := []string{accentStyle.Render(prompt.title)}
	for _, field := range prompt.fields {
		lines = append(lines,
			"",
			dimStyle.Render(field.label),
			prompt.form.InputView(field.name),
		)
	}
	lines = append(lines, "", dimStyle.Render(prompt.footer))
	return strings.Join(lines, "\n")
}

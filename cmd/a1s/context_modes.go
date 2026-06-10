package main

import (
	tea "charm.land/bubbletea/v2"
)

// contextModeEntry registers one modal sub-mode of the context table —
// screenRegistry/overlayRegistry one level down. Adding a mode means adding
// one entry here (plus the enum value before contextTableModeEnd); update
// routing, prompt rendering, and mode-specific sizing stay in one place.
// contextTableModeTable is the zero mode and deliberately has NO entry: it is
// the underlying table the modal modes interpose on (the analogue of
// overlayNone).
type contextModeEntry struct {
	// update handles every message while the mode is active.
	update func(s *contextTableScreen, m *model, msg tea.Msg) tea.Cmd
	// promptView renders the mode's modal body; promptView frames it and the
	// shell composes it over the table.
	promptView func(s *contextTableScreen, m *model) string
	// setSize applies mode-specific sizing after the shared table/forms
	// sizing. nil modes size the shared table's columns (the default arm).
	setSize func(s *contextTableScreen, w, h int)
}

var contextModeRegistry = map[contextTableMode]contextModeEntry{
	contextTableModeGroupPrompt: {
		update:     (*contextTableScreen).updateGroupPrompt,
		promptView: (*contextTableScreen).groupPromptView,
	},
	contextTableModeSDKPrompt: {
		update:     (*contextTableScreen).updateSDKPrompt,
		promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.sdkPromptSpec()) },
	},
	contextTableModeAssumeRolePrompt: {
		update:     (*contextTableScreen).updateAssumeRolePrompt,
		promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.assumeRolePromptSpec()) },
	},
	contextTableModeSSOPrompt: {
		update:     (*contextTableScreen).updateSSOPrompt,
		promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.ssoPromptSpec()) },
	},
	contextTableModeA1SSSOAccountRoles: {
		update:     (*contextTableScreen).updateA1SSSOAccountRoles,
		promptView: (*contextTableScreen).ssoAccountRolesPromptView,
		setSize: func(s *contextTableScreen, w, h int) {
			s.ssoRoleFlow.tbl.SetSize(w, h)
			s.ssoRoleFlow.tbl.SetColumns(s.a1sAccountRoleColumns())
		},
	},
	contextTableModeA1SSOAliasPrompt: {
		update:     (*contextTableScreen).updateA1SSOAliasPrompt,
		promptView: (*contextTableScreen).ssoAliasPromptView,
	},
	contextTableModeSSORegistrationModal: {
		update:     (*contextTableScreen).updateSSORegistrationModal,
		promptView: (*contextTableScreen).ssoRegistrationModalView,
	},
	contextTableModeRenamePrompt: {
		update:     (*contextTableScreen).updateRenamePrompt,
		promptView: func(s *contextTableScreen, _ *model) string { return s.renamePromptView() },
	},
	contextTableModeResourceCredentialSelect: {
		update:     (*contextTableScreen).updateRegionScopePrompt,
		promptView: (*contextTableScreen).resourceContextFlowView,
		setSize: func(s *contextTableScreen, w, h int) {
			s.regionFlow.credentialTbl.SetSize(w, h)
			s.regionFlow.credentialTbl.SetColumns(s.resCredentialColumns())
		},
	},
	contextTableModeResourceRegionPicker: {
		update:     (*contextTableScreen).updateRegionScopePrompt,
		promptView: (*contextTableScreen).resourceContextFlowView,
		setSize: func(s *contextTableScreen, w, h int) {
			s.regionFlow.regionTbl.SetSize(w, h)
			s.regionFlow.regionTbl.SetColumns(s.resRegionColumns())
		},
	},
	contextTableModeDeletePrompt: {
		update:     (*contextTableScreen).updateDeletePrompt,
		promptView: func(s *contextTableScreen, _ *model) string { return s.deletePromptView() },
	},
}

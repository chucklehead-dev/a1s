package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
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
	// helpBindings is the mode's live key help (required for every entry).
	helpBindings func(s *contextTableScreen, m *model) []key.Binding
	// helpLayout optionally splits help into header actions and footer
	// navigation; nil modes derive the layout from helpBindings.
	helpLayout func(s *contextTableScreen, m *model) helpLayout
	// textEntry reports whether the mode has a focused text input (global
	// single-char keys are suppressed while typing); nil means never.
	textEntry func(s *contextTableScreen) bool
	// loadingStatus is the mode's right-aligned activity text; nil means none.
	loadingStatus func(s *contextTableScreen) string
}

// Populated in init() rather than a var literal because mode handlers
// transitively reach functions that read this map (textEntryFocused,
// helpBindings) — the same static initialization cycle screenRegistry and
// builtinCommands document; an assignment statement is exempt from the
// compiler's cycle analysis.
var contextModeRegistry map[contextTableMode]contextModeEntry

func init() {
	contextModeRegistry = map[contextTableMode]contextModeEntry{
		contextTableModeGroupPrompt: {
			update:     (*contextTableScreen).updateGroupPrompt,
			promptView: (*contextTableScreen).groupPromptView,
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, m.browse.Session.Keys.Back}
			},
			textEntry: func(s *contextTableScreen) bool { return s.forms.group.AnyFocused() },
		},
		contextTableModeSDKPrompt: {
			update:     (*contextTableScreen).updateSDKPrompt,
			promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.sdkPromptSpec()) },
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, appkeys.FieldSwitch, m.browse.Session.Keys.Back}
			},
			textEntry: func(s *contextTableScreen) bool { return s.forms.sdk.AnyFocused() },
		},
		contextTableModeAssumeRolePrompt: {
			update:     (*contextTableScreen).updateAssumeRolePrompt,
			promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.assumeRolePromptSpec()) },
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, appkeys.FieldSwitch, m.browse.Session.Keys.Back}
			},
			textEntry: func(s *contextTableScreen) bool { return s.forms.assumeRole.AnyFocused() },
		},
		contextTableModeSSOPrompt: {
			update:     (*contextTableScreen).updateSSOPrompt,
			promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.ssoPromptSpec()) },
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, appkeys.FieldSwitch, m.browse.Session.Keys.Back}
			},
			textEntry: func(s *contextTableScreen) bool { return s.forms.sso.AnyFocused() },
		},
		contextTableModeA1SSSOAccountRoles: {
			update:     (*contextTableScreen).updateA1SSSOAccountRoles,
			promptView: (*contextTableScreen).ssoAccountRolesPromptView,
			setSize: func(s *contextTableScreen, w, h int) {
				s.ssoRoleFlow.tbl.SetSize(w, h)
				s.ssoRoleFlow.tbl.SetColumns(s.a1sAccountRoleColumns())
			},
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down, m.browse.Session.Keys.Select, key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")), appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, m.browse.Session.Keys.Back}
			},
			helpLayout: func(_ *contextTableScreen, m *model) helpLayout {
				return helpLayout{
					Header: []key.Binding{key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename"))},
					Footer: contextTableFooter(m, true, false, true),
				}
			},
			loadingStatus: (*contextTableScreen).ssoRolesLoadingStatus,
		},
		contextTableModeA1SSOAliasPrompt: {
			update:     (*contextTableScreen).updateA1SSOAliasPrompt,
			promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.ssoAliasPromptSpec()) },
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, m.browse.Session.Keys.Back}
			},
			textEntry: func(s *contextTableScreen) bool { return s.forms.rename.AnyFocused() },
		},
		contextTableModeSSORegistrationModal: {
			update:     (*contextTableScreen).updateSSORegistrationModal,
			promptView: (*contextTableScreen).ssoRegistrationModalView,
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{
					key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
					key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
					m.browse.Session.Keys.Back,
				}
			},
			helpLayout: func(_ *contextTableScreen, m *model) helpLayout {
				return helpLayout{
					Header: []key.Binding{
						key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
						key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
					},
					Footer: []key.Binding{m.browse.Session.Keys.Back},
				}
			},
		},
		contextTableModeRenamePrompt: {
			update:     (*contextTableScreen).updateRenamePrompt,
			promptView: func(s *contextTableScreen, _ *model) string { return formPromptView(s.renamePromptSpec()) },
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, m.browse.Session.Keys.Back}
			},
			textEntry: func(s *contextTableScreen) bool { return s.forms.rename.AnyFocused() },
		},
		contextTableModeResourceCredentialSelect: {
			update:     (*contextTableScreen).updateRegionScopePrompt,
			promptView: (*contextTableScreen).resourceContextFlowView,
			setSize: func(s *contextTableScreen, w, h int) {
				s.regionFlow.credentialTbl.SetSize(w, h)
				s.regionFlow.credentialTbl.SetColumns(s.resCredentialColumns())
			},
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down, m.browse.Session.Keys.Select, appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, m.browse.Session.Keys.Back}
			},
			helpLayout: func(_ *contextTableScreen, m *model) helpLayout {
				return helpLayout{Footer: contextTableFooter(m, true, false, true)}
			},
		},
		contextTableModeResourceRegionPicker: {
			update:     (*contextTableScreen).updateRegionScopePrompt,
			promptView: (*contextTableScreen).resourceContextFlowView,
			setSize: func(s *contextTableScreen, w, h int) {
				s.regionFlow.regionTbl.SetSize(w, h)
				s.regionFlow.regionTbl.SetColumns(s.resRegionColumns())
			},
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down, m.browse.Session.Keys.Select, appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, m.browse.Session.Keys.Back}
			},
			helpLayout: func(_ *contextTableScreen, m *model) helpLayout {
				return helpLayout{Footer: contextTableFooter(m, true, false, true)}
			},
			loadingStatus: (*contextTableScreen).regionPickerLoadingStatus,
		},
		contextTableModeDeletePrompt: {
			update:     (*contextTableScreen).updateDeletePrompt,
			promptView: func(s *contextTableScreen, _ *model) string { return s.deletePromptView() },
			helpBindings: func(_ *contextTableScreen, m *model) []key.Binding {
				return []key.Binding{m.browse.Session.Keys.Select, m.browse.Session.Keys.Back}
			},
		},
	}
}

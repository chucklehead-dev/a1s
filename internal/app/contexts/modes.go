package contexts

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
)

// ModeEntry registers one modal sub-mode of the context table —
// screenRegistry/overlayRegistry one level down. Adding a mode means adding
// one entry here (plus the enum value before TableModeEnd); update routing,
// prompt rendering, and mode-specific sizing stay in one place.
// TableModeTable is the zero mode and deliberately has NO entry: it is the
// underlying table the modal modes interpose on (the analogue of overlayNone).
type ModeEntry struct {
	// Update handles every message while the mode is active.
	Update func(c *Component, h Host, msg tea.Msg) tea.Cmd
	// PromptView renders the mode's modal body; the screen frames it and the
	// shell composes it over the table.
	PromptView func(c *Component, h Host) string
	// SetSize applies mode-specific sizing after the shared table/forms
	// sizing. nil modes size the shared table's columns (the default arm).
	SetSize func(c *Component, w, h int)
	// HelpBindings is the mode's live key help (required for every entry).
	HelpBindings func(c *Component, h Host) []key.Binding
	// HelpLayout optionally splits help into header actions and footer
	// navigation; nil modes derive the layout from HelpBindings.
	HelpLayout func(c *Component, h Host) appkeys.HelpLayout
	// TextEntry reports whether the mode has a focused text input (global
	// single-char keys are suppressed while typing); nil means never.
	TextEntry func(c *Component) bool
	// LoadingStatus is the mode's right-aligned activity text; nil means none.
	LoadingStatus func(c *Component) string
}

// Populated in init() rather than a var literal because mode handlers
// transitively reach functions that read this map (TextEntryFocused,
// helpBindings) — a static initialization cycle; an assignment statement is
// exempt from the compiler's cycle analysis.
var modeRegistry map[TableMode]ModeEntry

// RegisterMode installs a mode entry. TRANSITIONAL: it exists only so the
// app can register the one mode family (the SSO registration modal) that has
// not yet moved into this package; the final carve slice removes it and the
// modal registers in init() like every other mode.
// RegisteredMode reads a mode's entry (registry-completeness tests).
func RegisteredMode(mode TableMode) (ModeEntry, bool) {
	e, ok := modeRegistry[mode]
	return e, ok
}

// RegisteredModeCount reports how many modes are registered.
func RegisteredModeCount() int { return len(modeRegistry) }

func RegisterMode(mode TableMode, e ModeEntry) {
	modeRegistry[mode] = e
}

func init() {
	modeRegistry = map[TableMode]ModeEntry{
		TableModeGroupPrompt: {
			Update:     (*Component).updateGroupPrompt,
			PromptView: (*Component).groupPromptView,
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, c.Session.Keys.Back}
			},
			TextEntry: func(c *Component) bool { return c.Table.Forms.Group.AnyFocused() },
		},
		TableModeSDKPrompt: {
			Update: (*Component).updateSDKPrompt,
			PromptView: func(c *Component, _ Host) string {
				return c.formPromptView(c.sdkPromptSpec())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, appkeys.FieldSwitch, c.Session.Keys.Back}
			},
			TextEntry: func(c *Component) bool { return c.Table.Forms.SDK.AnyFocused() },
		},
		TableModeSDKProfilePicker: {
			Update:     (*Component).updateSDKProfilePicker,
			PromptView: (*Component).sdkProfilePickerPromptView,
			SetSize: func(c *Component, w, h int) {
				c.Table.SDKProfileFlow.Tbl.SetSize(w, h)
				c.Table.SDKProfileFlow.Tbl.SetColumns(c.Table.sdkProfileColumns())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down, c.Session.Keys.Select, key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "manual")), key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")), appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, c.Session.Keys.Back}
			},
			HelpLayout: func(c *Component, _ Host) appkeys.HelpLayout {
				return appkeys.HelpLayout{
					Header: []key.Binding{key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "manual")), key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))},
					Footer: tableFooter(c, true, false, true),
				}
			},
			TextEntry:     func(c *Component) bool { return c.Table.SDKProfileFlow.Filter.Active() },
			LoadingStatus: (*Component).sdkProfilesLoadingStatus,
		},
		TableModeAssumeRolePrompt: {
			Update: (*Component).updateAssumeRolePrompt,
			PromptView: func(c *Component, _ Host) string {
				return c.formPromptView(c.assumeRolePromptSpec())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, appkeys.FieldSwitch, c.Session.Keys.Back}
			},
			TextEntry: func(c *Component) bool { return c.Table.Forms.AssumeRole.AnyFocused() },
		},
		TableModeSSOPrompt: {
			Update: (*Component).updateSSOPrompt,
			PromptView: func(c *Component, _ Host) string {
				return c.formPromptView(c.ssoPromptSpec())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, appkeys.FieldSwitch, c.Session.Keys.Back}
			},
			TextEntry: func(c *Component) bool { return c.Table.Forms.SSO.AnyFocused() },
		},
		TableModeA1SSSOAccountRoles: {
			Update:     (*Component).updateA1SSSOAccountRoles,
			PromptView: (*Component).ssoAccountRolesPromptView,
			SetSize: func(c *Component, w, h int) {
				c.Table.SSORoleFlow.Tbl.SetSize(w, h)
				c.Table.SSORoleFlow.Tbl.SetColumns(c.Table.a1sAccountRoleColumns())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down, c.Session.Keys.Select, key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")), key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")), appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, c.Session.Keys.Back}
			},
			HelpLayout: func(c *Component, _ Host) appkeys.HelpLayout {
				return appkeys.HelpLayout{
					Header: []key.Binding{key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")), key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))},
					Footer: tableFooter(c, true, false, true),
				}
			},
			TextEntry:     func(c *Component) bool { return c.Table.SSORoleFlow.Filter.Active() },
			LoadingStatus: (*Component).ssoRolesLoadingStatus,
		},
		TableModeA1SSOAliasPrompt: {
			Update: (*Component).updateA1SSOAliasPrompt,
			PromptView: func(c *Component, _ Host) string {
				return c.formPromptView(c.ssoAliasPromptSpec())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, c.Session.Keys.Back}
			},
			TextEntry: func(c *Component) bool { return c.Table.Forms.Rename.AnyFocused() },
		},
		TableModeRenamePrompt: {
			Update: (*Component).updateRenamePrompt,
			PromptView: func(c *Component, _ Host) string {
				return c.formPromptView(c.renamePromptSpec())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, c.Session.Keys.Back}
			},
			TextEntry: func(c *Component) bool { return c.Table.Forms.Rename.AnyFocused() },
		},
		TableModeResourceCredentialSelect: {
			Update:     (*Component).updateRegionScopePrompt,
			PromptView: (*Component).resourceContextFlowView,
			SetSize: func(c *Component, w, h int) {
				c.Table.RegionFlow.CredentialTbl.SetSize(w, h)
				c.Table.RegionFlow.CredentialTbl.SetColumns(c.Table.resCredentialColumns())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down, c.Session.Keys.Select, key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")), appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, c.Session.Keys.Back}
			},
			HelpLayout: func(c *Component, _ Host) appkeys.HelpLayout {
				return appkeys.HelpLayout{
					Header: []key.Binding{key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))},
					Footer: tableFooter(c, true, false, true),
				}
			},
			TextEntry: func(c *Component) bool { return c.Table.RegionFlow.CredentialFilter.Active() },
		},
		TableModeResourceRegionPicker: {
			Update:     (*Component).updateRegionScopePrompt,
			PromptView: (*Component).resourceContextFlowView,
			SetSize: func(c *Component, w, h int) {
				c.Table.RegionFlow.RegionTbl.SetSize(w, h)
				c.Table.RegionFlow.RegionTbl.SetColumns(c.Table.resRegionColumns())
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down, c.Session.Keys.Select, key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")), appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, c.Session.Keys.Back}
			},
			HelpLayout: func(c *Component, _ Host) appkeys.HelpLayout {
				return appkeys.HelpLayout{
					Header: []key.Binding{key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))},
					Footer: tableFooter(c, true, false, true),
				}
			},
			TextEntry:     func(c *Component) bool { return c.Table.RegionFlow.RegionFilter.Active() },
			LoadingStatus: (*Component).regionPickerLoadingStatus,
		},
		TableModeSSORegistrationModal: {
			Update:     (*Component).updateSSORegistrationModal,
			PromptView: (*Component).ssoRegistrationModalView,
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{
					key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
					key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
					c.Session.Keys.Back,
				}
			},
			HelpLayout: func(c *Component, _ Host) appkeys.HelpLayout {
				return appkeys.HelpLayout{
					Header: []key.Binding{
						key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
						key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
					},
					Footer: []key.Binding{c.Session.Keys.Back},
				}
			},
		},
		TableModeDeletePrompt: {
			Update: (*Component).updateDeletePrompt,
			PromptView: func(c *Component, _ Host) string {
				return c.deletePromptView()
			},
			HelpBindings: func(c *Component, _ Host) []key.Binding {
				return []key.Binding{c.Session.Keys.Select, c.Session.Keys.Back}
			},
		},
	}
}

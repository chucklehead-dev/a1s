package contexts

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/selection"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

type TableKind int

const (
	TableCredentials TableKind = iota
	TableSSO
	TableResources
	TableAliases
	TableTypes
)

type TableMode int

const (
	TableModeTable TableMode = iota
	TableModeGroupPrompt
	TableModeSDKPrompt
	TableModeSDKProfilePicker
	TableModeAssumeRolePrompt
	TableModeSSOPrompt
	TableModeA1SSSOAccountRoles
	TableModeA1SSOAliasPrompt
	TableModeSSORegistrationModal
	TableModeRenamePrompt
	TableModeResourceCredentialSelect
	TableModeResourceRegionPicker
	TableModeDeletePrompt
	TableModeAliasEditPrompt
	TableModeAliasDeleteConfirm

	// TableModeEnd marks the end of the enum for registry-completeness
	// tests; keep it last when adding modes.
	TableModeEnd
)

// ResourceContextFlow reports whether the mode is one of the region-scope
// creation pickers.
func (mode TableMode) ResourceContextFlow() bool {
	return mode == TableModeResourceCredentialSelect || mode == TableModeResourceRegionPicker
}

type TableScreen struct {
	Kind              TableKind
	Mode              TableMode
	Tbl               table.Model
	BaseRows          []table.Row
	Rows              []table.Row
	Target            []config.ScopeRef
	Marks             selection.Model[config.ScopeRef]
	Forms             TableForms
	GroupIDs          []config.RegionScopeID
	CredentialIDs     []config.CredentialID
	CredentialMarks   selection.Model[config.CredentialID]
	SSORoleFlow       SSORoleFlow
	SDKProfileFlow    SDKProfileFlow
	RenameTarget      config.ScopeRef
	RenameCredID      config.CredentialID
	SSORegistrationID config.CredentialID
	SSORegistration   *SSOClient
	SSOAuthURI        string
	SSOAuthParams     DeviceAuthParams
	SSOAuthWaiting    bool
	SSOAuthErr        string
	RegionFlow        RegionScopeFlow
	DeletePlan        DeletePlan
	// AliasEdit holds the alias being edited/deleted in the alias table.
	// Empty string means a new alias is being added (+).
	AliasEdit string
	// TypeRows is the types table's source-of-truth catalogue (sorted by name);
	// TypeVisible maps a filtered cursor position back into it; TypeFilter holds
	// the `/` picker-filter state.
	TypeRows    []TypeRow
	TypeVisible []int
	TypeFilter  pickerFilter
	w, h        int
}

func NewTableScreen() TableScreen {
	return TableScreen{
		Tbl:            table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles())),
		SSORoleFlow:    newSSORoleFlow(),
		SDKProfileFlow: newSDKProfileFlow(),
		RegionFlow:     newRegionScopeFlow(),
		Forms:          newTableForms(),
		TypeFilter:     newPickerFilter(),
	}
}

func newAppTableView[K comparable]() tableview.Model[K] {
	return tableview.New[K](table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles())))
}

func (c *Component) open(h Host, kind TableKind) tea.Cmd {
	s := &c.Table
	_ = s
	s.Kind = kind
	s.Mode = TableModeTable
	s.BaseRows, s.Target = tableRows(c, h, kind)
	s.Marks = selection.New[config.ScopeRef]()
	s.GroupIDs = nil
	s.CredentialIDs = credentialContextIDs((*h.Config()))
	s.CredentialMarks = selection.New[config.CredentialID]()
	s.SSORoleFlow.reset()
	s.SDKProfileFlow.reset()
	s.RenameTarget = config.ScopeRef{}
	s.RenameCredID = ""
	s.SSORegistrationID = ""
	s.SSORegistration = nil
	s.SSOAuthURI = ""
	s.SSOAuthParams = DeviceAuthParams{}
	s.SSOAuthWaiting = false
	s.SSOAuthErr = ""
	s.RegionFlow.reset()
	s.DeletePlan = DeletePlan{}
	s.AliasEdit = ""
	s.TypeRows = nil
	s.TypeVisible = nil
	s.TypeFilter.Reset()
	s.Forms.reset()
	if kind == TableTypes {
		s.TypeRows = typeCatalogRows(h)
		c.rebuildTypeRows()
		s.Tbl.SetCursor(0)
		return nil
	}
	s.rebuildRows()
	s.Tbl.SetCursor(0)
	return nil
}

// SetTableSize sizes the table, forms, and the active mode's surfaces.
func (c *Component) SetTableSize(w, h int) {
	s := &c.Table
	s.w = w
	s.h = h
	s.Tbl.SetWidth(w)
	inputW := tuimodal.ContentWidth(w) - 2
	if inputW < 1 {
		inputW = 1
	}
	s.Forms.setWidth(inputW)
	if h < 1 {
		h = 1
	}
	s.Tbl.SetHeight(h)
	if e, ok := modeRegistry[s.Mode]; ok && e.SetSize != nil {
		e.SetSize(c, w, h)
		return
	}
	s.Tbl.SetColumns(s.columns())
}

func (c *Component) update(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	if e, ok := modeRegistry[s.Mode]; ok {
		return e.Update(c, h, msg)
	}
	return c.updateTableMode(h, msg)
}

// updateTableMode is the base table's own interaction: marks, delete, the
// per-kind creation hotkeys, and cursor movement. Modal modes interpose via
// modeRegistry before any of this runs.
func (c *Component) updateTableMode(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	if km, ok := msg.(tea.KeyPressMsg); ok {
		if s.Kind == TableTypes {
			if cmd, handled := c.handleTypeFilterKey(h, km); handled {
				return cmd
			}
		}
		if c.handleTableMarkKey(h, km) {
			return nil
		}
		if cmd, handled := c.handleTableHotkey(h, km); handled {
			return cmd
		}
	}
	var cmd tea.Cmd
	s.Tbl, cmd = s.Tbl.Update(msg)
	return cmd
}

// handleTableMarkKey applies the kind-specific mark/range/clear keys,
// reporting whether the key was consumed. Only the credentials and resources
// tables have markable rows.
func (c *Component) handleTableMarkKey(h Host, km tea.KeyPressMsg) bool {
	s := &c.Table
	switch s.Kind {
	case TableCredentials:
		switch {
		case browse.MarkRangeKey(km):
			c.markCredentialRangeToCursor(h)
		case browse.ClearMarksKey(km):
			s.clearCredentialMarks()
		case browse.ToggleMarkKey(km):
			c.toggleCurrentCredentialMark(h)
		default:
			return false
		}
		return true
	case TableResources:
		switch {
		case browse.MarkRangeKey(km):
			s.markRangeToCursor()
		case browse.ClearMarksKey(km):
			s.clearMarks()
		case browse.ToggleMarkKey(km):
			s.toggleCurrentMark()
		default:
			return false
		}
		return true
	default:
		return false
	}
}

// handleTableHotkey dispatches the delete key and the per-kind creation,
// rename, and activation hotkeys. handled=false lets the key fall through to
// the table's cursor handling.
func (c *Component) handleTableHotkey(h Host, km tea.KeyPressMsg) (tea.Cmd, bool) {
	s := &c.Table
	if key.Matches(km, c.Session.Keys.Delete) {
		if s.Kind == TableAliases {
			return c.openAliasDeleteConfirm(h), true
		}
		if s.Kind == TableTypes {
			// The types table is read-only; swallow delete rather than opening
			// the scope-delete prompt.
			return nil, true
		}
		return c.openDeletePrompt(h), true
	}
	switch km.String() {
	case "esc":
		return h.GoBack(), true
	case "enter":
		if s.Kind == TableAliases {
			return c.openAliasEditPrompt(h), true
		}
		if s.Kind == TableTypes {
			return c.selectTypeAtCursor(h), true
		}
		return c.activateSelectedTarget(h), true
	case "+":
		if s.Kind == TableAliases {
			return c.openAliasAddPrompt(h), true
		}
	case "a":
		if s.Kind == TableCredentials {
			return c.openAssumeRolePrompt(h), true
		}
	case "s":
		if s.Kind == TableCredentials {
			return c.openSDKProfilePicker(h), true
		}
	case "r":
		if s.Kind == TableCredentials {
			return c.openSSOPrompt(h), true
		}
		if s.Kind == TableResources {
			return c.openRegionScopePrompt(h), true
		}
	case "o":
		if s.Kind == TableCredentials {
			return c.openA1SSSOAccountRolesForSelection(h), true
		}
		// "o" is deliberately swallowed on the other kinds rather than
		// falling through to cursor handling.
		return nil, true
	case "R":
		if s.Kind != TableAliases {
			return c.openRenamePrompt(h), true
		}
	case "g":
		if s.Kind == TableResources {
			return c.openGroupPrompt(h), true
		}
	}
	return nil, false
}

func (s *TableScreen) rebuildRows() {
	s.Rows = make([]table.Row, len(s.BaseRows))
	for i, row := range s.BaseRows {
		out := append(table.Row(nil), row...)
		if s.showMarkColumn() {
			mark := ""
			if s.rowMarked(i) {
				mark = "*"
			}
			out = append(table.Row{mark}, out...)
		}
		s.Rows[i] = out
	}
	tableview.ReplaceData(&s.Tbl, s.columns(), s.Rows)
}

func (s *TableScreen) showMarkColumn() bool {
	return (s.Kind == TableResources && s.Marks.Count() > 0) ||
		(s.Kind == TableCredentials && s.CredentialMarks.Count() > 0)
}

func (s *TableScreen) rowMarked(idx int) bool {
	switch s.Kind {
	case TableResources:
		if idx < 0 || idx >= len(s.Target) {
			return false
		}
		return s.Marks.Marked(s.Target[idx])
	case TableCredentials:
		if idx < 0 || idx >= len(s.CredentialIDs) {
			return false
		}
		return s.CredentialMarks.Marked(s.CredentialIDs[idx])
	default:
		return false
	}
}

// MarkCount reports the active kind's mark total (tests read it).
func (s *TableScreen) MarkCount() int { return s.markCount() }

func (s *TableScreen) markCount() int {
	if s.Kind == TableCredentials {
		return s.CredentialMarks.Count()
	}
	return s.Marks.Count()
}

func (s *TableScreen) toggleCurrentMark() {
	if s.Marks.Toggle(s.Target, s.Tbl.Cursor(), selectableScopeRef) {
		s.rebuildRows()
	}
}

func (s *TableScreen) markRangeToCursor() {
	if s.Marks.MarkRange(s.Target, s.Tbl.Cursor(), selectableScopeRef) {
		s.rebuildRows()
	}
}

func (s *TableScreen) clearMarks() {
	if s.Marks.Clear() {
		s.rebuildRows()
	}
}

func (c *Component) toggleCurrentCredentialMark(h Host) {
	s := &c.Table
	_ = s
	if s.CredentialMarks.Toggle(s.CredentialIDs, s.Tbl.Cursor(), selectableSSORegistrationCredential((*h.Config()))) {
		s.rebuildRows()
	}
}

func (c *Component) markCredentialRangeToCursor(h Host) {
	s := &c.Table
	_ = s
	if s.CredentialMarks.MarkRange(s.CredentialIDs, s.Tbl.Cursor(), selectableSSORegistrationCredential((*h.Config()))) {
		s.rebuildRows()
	}
}

func (s *TableScreen) clearCredentialMarks() {
	if s.CredentialMarks.Clear() {
		s.rebuildRows()
	}
}

func selectableSSORegistrationCredential(cfg config.Config) func(int, config.CredentialID) bool {
	byID := make(map[config.CredentialID]config.CredentialProviderKind, len(cfg.Credentials))
	for _, credential := range cfg.Credentials {
		byID[credential.ID] = credential.Provider
	}
	return func(_ int, id config.CredentialID) bool {
		return byID[id] == config.CredentialProviderSSORegistration
	}
}

func credentialContextIDs(cfg config.Config) []config.CredentialID {
	ids := make([]config.CredentialID, 0, len(cfg.Credentials))
	for _, credential := range cfg.Credentials {
		ids = append(ids, credential.ID)
	}
	return ids
}

func selectableScopeRef(_ int, ref config.ScopeRef) bool {
	return ref.Complete()
}

func (c *Component) activateSelectedTarget(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if s.Kind == TableCredentials {
		cursor := s.Tbl.Cursor()
		if cursor < 0 || cursor >= len(h.Config().Credentials) {
			return nil
		}
		credential := h.Config().Credentials[cursor]
		if credential.Provider != config.CredentialProviderSSORegistration {
			return nil
		}
		return c.OpenSSORegistrationModal(h, credential.ID)
	}
	if s.Kind != TableResources {
		return nil
	}
	cursor := s.Tbl.Cursor()
	if cursor < 0 || cursor >= len(s.Target) {
		return nil
	}
	typeName := h.ActiveTypeName()
	if strings.TrimSpace(typeName) == "" {
		return h.ActivateTarget(s.Target[cursor], "", false, "⚠ could not activate scope")
	}
	h.OpenSurface(OverlayNone)
	return h.ActivateTarget(s.Target[cursor], typeName, true, "⚠ could not activate scope")
}

func (c *Component) view(h Host) string {
	s := &c.Table
	_ = s
	if prompt, ok := c.promptView(h); ok {
		return prompt
	}
	if s.Kind == TableTypes {
		return c.typeTableView()
	}
	if len(s.Rows) == 0 {
		return c.Session.Styles.Dim.Render(s.emptyMessage())
	}
	return s.Tbl.View()
}

// OpenTable resets and shows the context table for a kind (the app's
// navigation wrapper captures the return screen first).
func (c *Component) OpenTable(h Host, kind TableKind) tea.Cmd { return c.open(h, kind) }

// UpdateTable routes a message to the active table mode.
func (c *Component) UpdateTable(h Host, msg tea.Msg) tea.Cmd { return c.update(h, msg) }

// TableView renders the table or the active mode's framed modal.
func (c *Component) TableView(h Host) string { return c.view(h) }

// InBaseMode reports whether the plain table (no modal mode) is active —
// the command palette's availability gate.
func (c *Component) InBaseMode() bool { return c.Table.Mode == TableModeTable }

// InSSORolesMode reports whether the streamed SSO account/role picker is
// active — the app routes stream messages only then.
func (c *Component) InSSORolesMode() bool { return c.Table.Mode == TableModeA1SSSOAccountRoles }

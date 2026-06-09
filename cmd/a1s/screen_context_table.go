package main

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/selection"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

type contextTableKind int

const (
	contextTableCredentials contextTableKind = iota
	contextTableSSO
	contextTableResources
	contextTableAliases
)

type contextTableMode int

const (
	contextTableModeTable contextTableMode = iota
	contextTableModeGroupPrompt
	contextTableModeSDKPrompt
	contextTableModeAssumeRolePrompt
	contextTableModeSSOPrompt
	contextTableModeA1SSSOAccountRoles
	contextTableModeA1SSOAliasPrompt
	contextTableModeSSORegistrationModal
	contextTableModeRenamePrompt
	contextTableModeResourceCredentialSelect
	contextTableModeResourceRegionPicker
	contextTableModeDeletePrompt
)

func (mode contextTableMode) resourceContextFlow() bool {
	return mode == contextTableModeResourceCredentialSelect || mode == contextTableModeResourceRegionPicker
}

type contextTableScreen struct {
	kind               contextTableKind
	mode               contextTableMode
	tbl                table.Model
	baseRows           []table.Row
	rows               []table.Row
	target             []config.ScopeRef
	marks              selection.Model[config.ScopeRef]
	forms              contextTableForms
	groupIDs           []config.RegionScopeID
	credentialIDs      []config.CredentialID
	credentialMarks    selection.Model[config.CredentialID]
	a1sSsoIDs          []config.CredentialID
	a1sSelectedSso     config.CredentialID
	a1sFingerprints    map[config.CredentialID]string
	a1sLoad            loadProgress
	a1sAccountsKnown   int
	a1sAccountsDone    int
	a1sFreshStarted    map[config.CredentialID]bool
	a1sFreshPrior      map[string]a1sAccountRoleRow
	a1sRows            []a1sAccountRoleRow
	a1sTbl             tableview.Model[string]
	a1sRenameIndex     int
	a1sErr             string
	renameTarget       config.ScopeRef
	renameCredID       config.CredentialID
	ssoRegistrationID  config.CredentialID
	ssoRegistration    *ssoClient
	ssoAuthURI         string
	ssoAuthParams      deviceAuthParams
	ssoAuthWaiting     bool
	ssoAuthErr         string
	resCredentialIDs   []config.CredentialID
	resCredentialRows  []table.Row
	resCredentialTbl   tableview.Model[config.CredentialID]
	resSelectedCred    config.CredentialID
	resSelectedCreds   []config.CredentialID
	resCredentialAlias string
	resFingerprint     string
	resFingerprints    map[config.CredentialID]string
	resRegionSources   map[string][]config.CredentialID
	resLoad            loadProgress
	resRegions         []regionItem
	resRegionTbl       tableview.Model[string]
	resErr             string
	deletePlan         contextDeletePlan
	w, h               int
}

func newContextTableScreen() contextTableScreen {
	return contextTableScreen{
		tbl:              table.New(table.WithFocused(true), table.WithStyles(appTableStyles())),
		a1sTbl:           newAppTableView[string](),
		resCredentialTbl: newAppTableView[config.CredentialID](),
		resRegionTbl:     newAppTableView[string](),
		forms:            newContextTableForms(),
	}
}

func newAppTableView[K comparable]() tableview.Model[K] {
	return tableview.New[K](table.New(table.WithFocused(true), table.WithStyles(appTableStyles())))
}

func (m *model) openContextTable(kind contextTableKind) tea.Cmd {
	if m.state != screenContextTable {
		m.contextTableReturnState = m.state
		m.contextTableReturnSet = true
	}
	m.state = screenContextTable
	m.overlay = overlayNone
	m.status = ""
	m.propagateSize()
	return m.contextTable.open(m, kind)
}

func (s *contextTableScreen) open(m *model, kind contextTableKind) tea.Cmd {
	s.kind = kind
	s.mode = contextTableModeTable
	s.baseRows, s.target = contextTableRows(m, kind)
	s.marks = selection.New[config.ScopeRef]()
	s.groupIDs = nil
	s.credentialIDs = credentialContextIDs(m.cfg)
	s.credentialMarks = selection.New[config.CredentialID]()
	s.a1sSsoIDs = nil
	s.a1sSelectedSso = ""
	s.a1sFingerprints = nil
	s.a1sLoad.Reset()
	s.a1sAccountsKnown = 0
	s.a1sAccountsDone = 0
	s.a1sFreshStarted = nil
	s.a1sFreshPrior = nil
	s.a1sRows = nil
	s.a1sTbl = newAppTableView[string]()
	s.a1sRenameIndex = -1
	s.a1sErr = ""
	s.renameTarget = config.ScopeRef{}
	s.renameCredID = ""
	s.ssoRegistrationID = ""
	s.ssoRegistration = nil
	s.ssoAuthURI = ""
	s.ssoAuthParams = deviceAuthParams{}
	s.ssoAuthWaiting = false
	s.ssoAuthErr = ""
	s.resCredentialIDs = nil
	s.resCredentialRows = nil
	s.resCredentialTbl = newAppTableView[config.CredentialID]()
	s.resSelectedCred = ""
	s.resSelectedCreds = nil
	s.resCredentialAlias = ""
	s.resFingerprint = ""
	s.resFingerprints = nil
	s.resRegionSources = nil
	s.resLoad.Reset()
	s.resRegions = nil
	s.resRegionTbl = newAppTableView[string]()
	s.resErr = ""
	s.deletePlan = contextDeletePlan{}
	s.forms.reset()
	s.rebuildRows()
	s.tbl.SetCursor(0)
	return nil
}

func (s *contextTableScreen) setSize(w, h int) {
	s.w = w
	s.h = h
	s.tbl.SetWidth(w)
	inputW := modalContentWidth(w) - 2
	if inputW < 1 {
		inputW = 1
	}
	s.forms.setWidth(inputW)
	if h < 1 {
		h = 1
	}
	s.tbl.SetHeight(h)
	switch s.mode {
	case contextTableModeA1SSSOAccountRoles:
		s.a1sTbl.SetSize(w, h)
		s.a1sTbl.SetColumns(s.a1sAccountRoleColumns())
	case contextTableModeSSORegistrationModal:
		s.tbl.SetColumns(s.columns())
	case contextTableModeResourceCredentialSelect:
		s.resCredentialTbl.SetSize(w, h)
		s.resCredentialTbl.SetColumns(s.resCredentialColumns())
	case contextTableModeResourceRegionPicker:
		s.resRegionTbl.SetSize(w, h)
		s.resRegionTbl.SetColumns(s.resRegionColumns())
	default:
		s.tbl.SetColumns(s.columns())
	}
}

func (s *contextTableScreen) update(m *model, msg tea.Msg) tea.Cmd {
	switch s.mode {
	case contextTableModeGroupPrompt:
		return s.updateGroupPrompt(m, msg)
	case contextTableModeSDKPrompt:
		return s.updateSDKPrompt(m, msg)
	case contextTableModeAssumeRolePrompt:
		return s.updateAssumeRolePrompt(m, msg)
	case contextTableModeSSOPrompt:
		return s.updateSSOPrompt(m, msg)
	case contextTableModeA1SSSOAccountRoles:
		return s.updateA1SSSOAccountRoles(m, msg)
	case contextTableModeA1SSOAliasPrompt:
		return s.updateA1SSOAliasPrompt(m, msg)
	case contextTableModeSSORegistrationModal:
		return s.updateSSORegistrationModal(m, msg)
	case contextTableModeRenamePrompt:
		return s.updateRenamePrompt(m, msg)
	case contextTableModeResourceCredentialSelect, contextTableModeResourceRegionPicker:
		return s.updateRegionScopePrompt(m, msg)
	case contextTableModeDeletePrompt:
		return s.updateDeletePrompt(m, msg)
	}
	if km, ok := msg.(tea.KeyPressMsg); ok {
		if s.kind == contextTableCredentials {
			if resourceMarkRangeKey(km) {
				s.markCredentialRangeToCursor(m)
				return nil
			}
			if resourceClearMarksKey(km) {
				s.clearCredentialMarks()
				return nil
			}
			if resourceToggleMarkKey(km) {
				s.toggleCurrentCredentialMark(m)
				return nil
			}
		}
		if s.kind == contextTableResources {
			if resourceMarkRangeKey(km) {
				s.markRangeToCursor()
				return nil
			}
			if resourceClearMarksKey(km) {
				s.clearMarks()
				return nil
			}
			if resourceToggleMarkKey(km) {
				s.toggleCurrentMark()
				return nil
			}
		}
		if key.Matches(km, m.keys.Delete) && s.kind != contextTableAliases {
			return s.openDeletePrompt(m)
		}
		switch km.String() {
		case "esc":
			return m.goBack()
		case "enter":
			return s.activateSelectedTarget(m)
		case "a":
			if s.kind == contextTableCredentials {
				return s.openAssumeRolePrompt(m)
			}
		case "s":
			if s.kind == contextTableCredentials {
				return s.openSDKPrompt(m)
			}
		case "r":
			if s.kind == contextTableCredentials {
				return s.openSSOPrompt(m)
			}
			if s.kind == contextTableResources {
				return s.openRegionScopePrompt(m)
			}
		case "o":
			switch s.kind {
			case contextTableCredentials:
				return s.openA1SSSOAccountRolesForSelection(m)
			}
			return nil
		case "R":
			if s.kind != contextTableAliases {
				return s.openRenamePrompt(m)
			}
		case "g":
			if s.kind == contextTableResources {
				return s.openGroupPrompt(m)
			}
		}
	}
	var cmd tea.Cmd
	s.tbl, cmd = s.tbl.Update(msg)
	return cmd
}

func (s *contextTableScreen) rebuildRows() {
	s.rows = make([]table.Row, len(s.baseRows))
	for i, row := range s.baseRows {
		out := append(table.Row(nil), row...)
		if s.showMarkColumn() {
			mark := ""
			if s.rowMarked(i) {
				mark = "*"
			}
			out = append(table.Row{mark}, out...)
		}
		s.rows[i] = out
	}
	tableview.ReplaceData(&s.tbl, s.columns(), s.rows)
}

func (s *contextTableScreen) showMarkColumn() bool {
	return (s.kind == contextTableResources && s.marks.Count() > 0) ||
		(s.kind == contextTableCredentials && s.credentialMarks.Count() > 0)
}

func (s *contextTableScreen) rowMarked(idx int) bool {
	switch s.kind {
	case contextTableResources:
		if idx < 0 || idx >= len(s.target) {
			return false
		}
		return s.marks.Marked(s.target[idx])
	case contextTableCredentials:
		if idx < 0 || idx >= len(s.credentialIDs) {
			return false
		}
		return s.credentialMarks.Marked(s.credentialIDs[idx])
	default:
		return false
	}
}

func (s *contextTableScreen) markCount() int {
	if s.kind == contextTableCredentials {
		return s.credentialMarks.Count()
	}
	return s.marks.Count()
}

func (s *contextTableScreen) toggleCurrentMark() {
	if s.marks.Toggle(s.target, s.tbl.Cursor(), selectableScopeRef) {
		s.rebuildRows()
	}
}

func (s *contextTableScreen) markRangeToCursor() {
	if s.marks.MarkRange(s.target, s.tbl.Cursor(), selectableScopeRef) {
		s.rebuildRows()
	}
}

func (s *contextTableScreen) nearestMarkedRow(cursor int) int {
	best := -1
	bestDist := len(s.target) + 1
	for i := range s.target {
		if !s.rowMarked(i) {
			continue
		}
		dist := i - cursor
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist || (dist == bestDist && (best < 0 || i < best)) {
			best = i
			bestDist = dist
		}
	}
	return best
}

func (s *contextTableScreen) clearMarks() {
	if s.marks.Clear() {
		s.rebuildRows()
	}
}

func (s *contextTableScreen) toggleCurrentCredentialMark(m *model) {
	if s.credentialMarks.Toggle(s.credentialIDs, s.tbl.Cursor(), selectableSSORegistrationCredential(m.cfg)) {
		s.rebuildRows()
	}
}

func (s *contextTableScreen) markCredentialRangeToCursor(m *model) {
	if s.credentialMarks.MarkRange(s.credentialIDs, s.tbl.Cursor(), selectableSSORegistrationCredential(m.cfg)) {
		s.rebuildRows()
	}
}

func (s *contextTableScreen) clearCredentialMarks() {
	if s.credentialMarks.Clear() {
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

func (s *contextTableScreen) activateSelectedTarget(m *model) tea.Cmd {
	if s.kind == contextTableCredentials {
		cursor := s.tbl.Cursor()
		if cursor < 0 || cursor >= len(m.cfg.Credentials) {
			return nil
		}
		credential := m.cfg.Credentials[cursor]
		if credential.Provider != config.CredentialProviderSSORegistration {
			return nil
		}
		return s.openSSORegistrationModal(m, credential.ID)
	}
	if s.kind != contextTableResources {
		return nil
	}
	cursor := s.tbl.Cursor()
	if cursor < 0 || cursor >= len(s.target) {
		return nil
	}
	typeName := currentResourceType(m)
	if strings.TrimSpace(typeName) == "" {
		cmd, ok := m.activateTargetForTypeSelection(s.target[cursor])
		if !ok && m.status == "" && !m.credentialPromptOpen() {
			m.status = "⚠ could not activate scope"
		}
		return cmd
	}
	m.overlay = overlayNone
	cmd, ok := m.activateTarget(s.target[cursor], typeName, true)
	if !ok && m.status == "" && !m.credentialPromptOpen() {
		m.status = "⚠ could not activate scope"
	}
	return cmd
}

func currentResourceType(m *model) string {
	if m == nil {
		return ""
	}
	if m.aws != nil && strings.TrimSpace(m.aws.typeName) != "" {
		return m.aws.typeName
	}
	if strings.TrimSpace(m.cfg.ActiveScope.ResourceType) != "" {
		return m.cfg.ActiveScope.ResourceType
	}
	return ""
}

func (s *contextTableScreen) view(m *model) string {
	if prompt, ok := s.promptView(m); ok {
		return prompt
	}
	if len(s.rows) == 0 {
		return dimStyle.Render(s.emptyMessage())
	}
	return s.tbl.View()
}

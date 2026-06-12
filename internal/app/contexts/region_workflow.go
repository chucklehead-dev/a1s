package contexts

// This file owns the region-scope creation flow's state machine: the
// credential-select and region-picker modes, their key dispatch and load
// handling, and the flow view. Row presentation lives in
// region_workflow_rows.go; scope creation in region_workflow_create.go.

import (
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	loadprogress "github.com/chucklehead-dev/a1s/internal/app/progress"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

type RegionScopeFlow struct {
	CredentialIDs    []config.CredentialID
	CredentialRows   []table.Row
	CredentialTbl    tableview.Model[config.CredentialID]
	SelectedCred     config.CredentialID
	SelectedCreds    []config.CredentialID
	CredentialAlias  string
	Fingerprint      string
	Fingerprints     map[config.CredentialID]string
	RegionSources    map[string][]config.CredentialID
	Load             loadprogress.Tracker
	Regions          []RegionItem
	RegionTbl        tableview.Model[string]
	Err              string
	CredentialFilter pickerFilter
	RegionFilter     pickerFilter
}

func newRegionScopeFlow() RegionScopeFlow {
	return RegionScopeFlow{
		CredentialTbl:    newAppTableView[config.CredentialID](),
		RegionTbl:        newAppTableView[string](),
		CredentialFilter: newPickerFilter(),
		RegionFilter:     newPickerFilter(),
	}
}

func (f *RegionScopeFlow) reset() {
	*f = newRegionScopeFlow()
}

func (c *Component) openResourceCredentialSelect(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	return s.RegionFlow.openCredentialSelect(c, h)
}

func (f *RegionScopeFlow) openCredentialSelect(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 || c.Runtime == nil {
		h.SetStatus("⚠ fix scope config before creating region scopes")
		return nil
	}
	s.Mode = TableModeResourceCredentialSelect
	f.CredentialIDs = make([]config.CredentialID, 0, len(h.Config().Credentials))
	rows := make([]table.Row, 0, len(h.Config().Credentials))
	for _, credential := range h.Config().Credentials {
		if credential.Provider == config.CredentialProviderSSORegistration {
			continue
		}
		f.CredentialIDs = append(f.CredentialIDs, credential.ID)
		rows = append(rows, table.Row{
			firstNonEmpty(credential.Alias, string(credential.ID)),
			credentialContextParent(c, h, credential),
			string(credential.Provider),
			credentialContextDetails(c, h, credential),
		})
	}
	if len(f.CredentialIDs) == 0 {
		h.SetStatus("⚠ create an AWS-resolving credential before creating region scopes")
		return nil
	}
	f.CredentialTbl = newAppTableView[config.CredentialID]()
	if s.h < 1 {
		f.CredentialTbl.SetSize(s.w, 1)
	} else {
		f.CredentialTbl.SetSize(s.w, s.h)
	}
	f.SelectedCred = ""
	f.SelectedCreds = nil
	f.CredentialRows = rows
	f.CredentialAlias = ""
	f.Fingerprint = ""
	f.Fingerprints = nil
	f.RegionSources = nil
	f.Load.Reset()
	f.Regions = nil
	f.RegionTbl = newAppTableView[string]()
	f.Err = ""
	f.CredentialFilter.Reset()
	f.RegionFilter.Reset()
	f.rebuildCredentialRows(s)
	f.CredentialTbl.SetCursor(0)
	h.SetStatus("")
	return nil
}

func (c *Component) updateRegionScopeFlow(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return s.RegionFlow.update(c, h, msg)
}

func (f *RegionScopeFlow) update(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch s.Mode {
	case TableModeResourceCredentialSelect:
		return f.updateCredentialSelect(c, h, msg)
	case TableModeResourceRegionPicker:
		return f.updateRegionPicker(c, h, msg)
	default:
		return nil
	}
}

func (f *RegionScopeFlow) updateCredentialSelect(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return f.CredentialTbl.Update(msg)
	}
	if f.CredentialFilter.Active() {
		return f.updateCredentialFilterEntry(s, km)
	}
	switch {
	case browse.MarkRangeKey(km):
		f.markCredentialRangeToCursor(s)
		return nil
	case browse.ClearMarksKey(km):
		f.clearCredentialMarks(s)
		return nil
	case browse.ToggleMarkKey(km):
		f.toggleCurrentCredentialMark(s)
		return nil
	}
	switch km.String() {
	case "/":
		f.CredentialFilter.Open()
		f.rebuildCredentialRows(s)
		return nil
	case "enter":
		ids := f.selectedCredentialIDs()
		if len(ids) == 0 {
			return nil
		}
		return f.openRegionPicker(c, h, ids)
	case "esc":
		s.Mode = TableModeTable
		_ = c.open(h, TableResources)
		h.SetStatus("region scope creation cancelled")
		return nil
	}
	return f.CredentialTbl.Update(msg)
}

// updateCredentialFilterEntry drives the credential picker's inline filter.
func (f *RegionScopeFlow) updateCredentialFilterEntry(s *TableScreen, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if f.CredentialFilter.input.Value() != "" {
			// First esc: clear query, keep entry open.
			f.CredentialFilter.input.SetValue("")
			f.CredentialFilter.query = ""
			f.rebuildCredentialRows(s)
			return nil
		}
		// Second esc: close filter entry entirely.
		f.CredentialFilter.Reset()
		f.rebuildCredentialRows(s)
		return nil
	case "enter":
		f.CredentialFilter.Commit()
		f.rebuildCredentialRows(s)
		return nil
	}
	ev, cmd := f.CredentialFilter.input.Update(msg)
	_ = ev
	f.rebuildCredentialRows(s)
	return cmd
}

// OpenResourceRegionPicker opens the region picker for the given credentials
// (the credential challenge's retry path re-enters here).
func (c *Component) OpenResourceRegionPicker(h Host, ids []config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	return s.RegionFlow.openRegionPicker(c, h, ids)
}

func (f *RegionScopeFlow) openRegionPicker(c *Component, h Host, ids []config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	s.Mode = TableModeResourceRegionPicker
	f.SelectedCred = ""
	if len(ids) == 1 {
		f.SelectedCred = ids[0]
	}
	f.SelectedCreds = append([]config.CredentialID(nil), ids...)
	f.CredentialAlias = resourceCredentialSelectionLabel(c, h, ids)
	f.Fingerprints = make(map[config.CredentialID]string, len(ids))
	f.Fingerprint = ""
	f.RegionTbl = newAppTableView[string]()
	if s.h < 1 {
		f.RegionTbl.SetSize(s.w, 1)
	} else {
		f.RegionTbl.SetSize(s.w, s.h)
	}
	f.RegionSources = make(map[string][]config.CredentialID)
	f.Load.Reset()
	f.Err = ""
	f.RegionFilter.Reset()
	f.setRegionRows(s, nil)
	cmds := make([]tea.Cmd, 0, len(ids)+1)
	for _, id := range ids {
		fingerprint := CredentialContextFingerprint((*h.Config()), id)
		f.Fingerprints[id] = fingerprint
		if len(ids) == 1 {
			f.Fingerprint = fingerprint
		}
		if cached, ok := c.Session.ScopeCache.GetCredentialRegions(string(id), fingerprint); ok {
			f.addRegionItems(&c.Table, id, RegionItemsFromCache(cached))
		}
		f.Load.Begin(1)
		cmds = append(cmds, LoadCredentialRegionsCmd(id, fingerprint, c.Runtime.Resolver(), c.regionListerFor, c.Session.ScopeCache))
	}
	f.RegionTbl.SetCursor(0)
	h.SetStatus("")
	return tea.Batch(append([]tea.Cmd{h.SetBusy(true)}, cmds...)...)
}

func (f *RegionScopeFlow) updateRegionPicker(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch msg := msg.(type) {
	case CredentialRegionsLoadedMsg:
		if !f.fingerprintMatches(msg.CredentialContextID, msg.Fingerprint) {
			return nil
		}
		f.finishLoad(c, h)
		f.Err = ""
		f.addRegionItems(&c.Table, msg.CredentialContextID, msg.Items)
		return nil
	case CredentialRegionsLoadErrMsg:
		if !f.fingerprintMatches(msg.CredentialContextID, msg.Fingerprint) {
			return nil
		}
		f.finishLoad(c, h)
		if c.OpenCredentialChallenge(h, msg.Err, ChallengeRetry{
			Kind:         RetryResourceRegions,
			CredentialID: msg.CredentialContextID,
		}) {
			return nil
		}
		f.Err = awserror.Format(msg.Err)
		if len(f.Regions) > 0 {
			h.SetStatus("⚠ could not refresh regions; using cached regions")
		}
		return nil
	case tea.KeyPressMsg:
		if f.RegionFilter.Active() {
			return f.updateRegionFilterEntry(s, msg)
		}
		switch {
		case browse.MarkRangeKey(msg):
			f.markRegionRangeToCursor(s)
			return nil
		case browse.ClearMarksKey(msg):
			f.clearRegionMarks(s)
			return nil
		case browse.ToggleMarkKey(msg):
			f.toggleCurrentRegionMark(s)
			return nil
		}
		switch msg.String() {
		case "/":
			f.RegionFilter.Open()
			f.rebuildRegionRows(s)
			return nil
		case "enter":
			return f.submitSelectedRegions(c, h)
		case "esc":
			if f.RegionFilter.Query() != "" {
				// esc while filter is committed but entry is closed: clear filter.
				f.RegionFilter.Reset()
				f.rebuildRegionRows(s)
				return nil
			}
			return f.openCredentialSelect(c, h)
		}
	}
	var cmd tea.Cmd
	cmd = f.RegionTbl.Update(msg)
	return cmd
}

// updateRegionFilterEntry drives the region picker's inline filter.
func (f *RegionScopeFlow) updateRegionFilterEntry(s *TableScreen, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if f.RegionFilter.input.Value() != "" {
			// First esc: clear query, keep entry open.
			f.RegionFilter.input.SetValue("")
			f.RegionFilter.query = ""
			f.rebuildRegionRows(s)
			return nil
		}
		// Second esc: close filter entry entirely.
		f.RegionFilter.Reset()
		f.rebuildRegionRows(s)
		return nil
	case "enter":
		f.RegionFilter.Commit()
		f.rebuildRegionRows(s)
		return nil
	}
	ev, cmd := f.RegionFilter.input.Update(msg)
	_ = ev
	f.rebuildRegionRows(s)
	return cmd
}

func (f *RegionScopeFlow) finishLoad(c *Component, h Host) {
	f.Load.Finish()
	_ = h.SetBusy(f.Load.Active())
}

func (f *RegionScopeFlow) fingerprintMatches(id config.CredentialID, fingerprint string) bool {
	if len(f.Fingerprints) > 0 {
		return fingerprint == f.Fingerprints[id]
	}
	return id == f.SelectedCred && fingerprint == f.Fingerprint
}

func (c *Component) resourceContextFlowView(h Host) string {
	s := &c.Table
	_ = s
	return s.RegionFlow.view(c, h)
}

func (f *RegionScopeFlow) view(c *Component, _ Host) string {
	s := &c.Table
	if s.Mode == TableModeResourceCredentialSelect {
		credTitle := "Choose Credential"
		if q := f.CredentialFilter.Query(); q != "" {
			credTitle += " [/" + q + "]"
		}
		lines := []string{c.Session.Styles.Accent.Render(credTitle)}
		if f.CredentialFilter.Active() {
			lines = append(lines, c.Session.Styles.Dim.Render(f.CredentialFilter.promptLine()))
		}
		lines = append(lines, "", f.CredentialTbl.View())
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	if s.Mode == TableModeResourceRegionPicker {
		regionTitle := "Create Region Scopes"
		if q := f.RegionFilter.Query(); q != "" {
			regionTitle += " [/" + q + "]"
		}
		lines := []string{
			c.Session.Styles.Accent.Render(regionTitle),
			c.Session.Styles.Dim.Render("Credential: " + f.CredentialAlias),
		}
		if f.Load.Active() {
			lines = append(lines, c.Session.Styles.Dim.Render("refreshing enabled regions..."))
		}
		if f.Err != "" {
			lines = append(lines, c.Session.Styles.Err.Render("⚠ could not refresh regions: "+f.Err))
		}
		if f.RegionFilter.Active() {
			lines = append(lines, c.Session.Styles.Dim.Render(f.RegionFilter.promptLine()))
		}
		lines = append(lines, "", f.RegionTbl.View())
		if len(f.Regions) == 0 {
			lines = append(lines, c.Session.Styles.Dim.Render("no enabled regions available"))
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	return c.Session.Styles.Dim.Render("region scope creation cancelled")
}

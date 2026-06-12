package contexts

// This file owns the SDK profile picker's flow state machine: entry from the
// credentials table ('s'), the async shared-config discovery load, key
// dispatch, and credential creation on submit. Row presentation/merging lives
// in sdk_profiles_rows.go. The manual-entry form stays in prompt_sdk.go and
// remains reachable from the picker via 'm' (the fallback when discovery
// finds nothing — or the profile the user wants is not in the files yet).

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	loadprogress "github.com/chucklehead-dev/a1s/internal/app/progress"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// SDKProfileRow is one discovered shared-config profile row in the picker.
type SDKProfileRow struct {
	Item   SDKProfileItem
	Alias  string
	Exists bool
}

// Key identifies the row for table marks (the profile name is unique after
// the discovery merge).
func (r SDKProfileRow) Key() string { return r.Item.Name }

type SDKProfileFlow struct {
	// Gen discriminates async discovery results: it survives flow resets so a
	// stale in-flight load can never match a reopened picker.
	Gen    int
	Load   loadprogress.Tracker
	Rows   []SDKProfileRow
	Tbl    tableview.Model[string]
	Filter pickerFilter
}

func newSDKProfileFlow() SDKProfileFlow {
	return SDKProfileFlow{
		Tbl:    newAppTableView[string](),
		Filter: newPickerFilter(),
	}
}

// reset clears the flow but keeps Gen (the stale-guard discriminator).
func (f *SDKProfileFlow) reset() {
	gen := f.Gen
	*f = newSDKProfileFlow()
	f.Gen = gen
}

func (c *Component) openSDKProfilePicker(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if len(c.Issues) > 0 {
		h.SetStatus("⚠ fix scope config before creating credentials")
		return nil
	}
	return s.SDKProfileFlow.open(c, h)
}

func (f *SDKProfileFlow) open(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	s.Mode = TableModeSDKProfilePicker
	f.Gen++
	f.Load.Reset()
	f.Rows = nil
	f.Filter.Reset()
	if s.h < 1 {
		f.Tbl.SetSize(s.w, 1)
	} else {
		f.Tbl.SetSize(s.w, s.h)
	}
	f.Tbl.ClearMarks()
	f.Tbl.SetData(s.sdkProfileColumns(), nil, nil)
	f.Tbl.SetCursor(0)
	f.Load.Begin(1)
	h.SetStatus("")
	return tea.Batch(h.SetBusy(true), LoadSDKProfilesCmd(f.Gen, c.sdkProfileDiscoverer()))
}

func (c *Component) updateSDKProfilePicker(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return s.SDKProfileFlow.update(c, h, msg)
}

func (f *SDKProfileFlow) update(c *Component, h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch msg := msg.(type) {
	case SDKProfilesLoadedMsg:
		if msg.Gen != f.Gen {
			return nil
		}
		f.Load.Finish()
		_ = h.SetBusy(f.Load.Active())
		f.SetItems(c, h, msg.Items)
		return nil
	case tea.KeyPressMsg:
		if f.Filter.Active() {
			return f.updateFilterEntry(c, h, s, msg)
		}
		switch {
		case browse.MarkRangeKey(msg):
			f.markRangeToCursor(s)
			return nil
		case browse.ClearMarksKey(msg):
			f.clearMarks(s)
			return nil
		case browse.ToggleMarkKey(msg):
			f.toggleCurrentMark(s)
			return nil
		}
		switch msg.String() {
		case "/":
			f.Filter.Open()
			f.RebuildRows(s)
			return nil
		case "m":
			// Manual entry: the original two-field form. Esc there returns
			// to this picker (sdkPromptSpec's cancelMode).
			return c.openSDKPrompt(h)
		case "enter":
			return f.submit(c, h)
		case "esc":
			s.Mode = TableModeTable
			_ = c.open(h, TableCredentials)
			h.SetStatus("SDK credential creation cancelled")
			return nil
		}
	}
	return f.Tbl.Update(msg)
}

// updateFilterEntry drives the picker's inline filter, mirroring the SSO role
// picker: each typed character narrows the table live; esc first clears a
// non-empty query and on a second esc closes the filter entry.
func (f *SDKProfileFlow) updateFilterEntry(c *Component, h Host, s *TableScreen, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if f.Filter.input.Value() != "" {
			// First esc: clear the live query, keep entry open.
			f.Filter.input.SetValue("")
			f.Filter.query = ""
			f.RebuildRows(s)
			return nil
		}
		// Second esc (empty input): close filter entry entirely.
		f.Filter.Reset()
		f.RebuildRows(s)
		return nil
	case "enter":
		// Commit the filter: close prompt entry but keep the query active.
		f.Filter.Commit()
		f.RebuildRows(s)
		return nil
	}
	ev, cmd := f.Filter.input.Update(msg)
	_ = ev
	f.RebuildRows(s)
	return cmd
}

func (f *SDKProfileFlow) submit(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	selected := f.selectedKeys()
	if len(selected) == 0 {
		h.SetStatus("⚠ mark or select profile rows to create")
		return nil
	}
	// Build the new credentials against a scratch copy first so the no-op
	// case (everything already exists) keeps its early return, while ID
	// generation still dedupes against credentials created earlier in the
	// same batch (the SSO role flow's idiom).
	scratch := (*h.Config())
	scratch.Credentials = append([]config.Credential(nil), h.Config().Credentials...)
	toCreate := make([]config.Credential, 0, len(selected))
	for _, key := range selected {
		idx := f.rowIndex(key)
		if idx < 0 {
			continue
		}
		row := f.Rows[idx]
		if row.Exists {
			continue
		}
		credential := config.Credential{
			ID:         NewCredentialID(row.Alias, scratch),
			Alias:      row.Alias,
			Provider:   config.CredentialProviderSDKProfile,
			SDKProfile: &config.SDKProfileCredentialProvider{Profile: row.Item.Name},
		}
		toCreate = append(toCreate, credential)
		scratch.Credentials = append(scratch.Credentials, credential)
	}
	if len(toCreate) == 0 {
		h.SetStatus("⚠ selected profiles already have credentials")
		return nil
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		cfg.Credentials = append(cfg.Credentials, toCreate...)
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create credentials: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	_ = c.open(h, TableCredentials)
	h.SetStatus(fmt.Sprintf("created %d SDK profile credential(s)", len(toCreate)))
	return nil
}

// sdkProfilePickerModeEntry is the picker's modeRegistry entry, defined here
// with the flow it routes to (modes.go references it from init()).
func sdkProfilePickerModeEntry() ModeEntry {
	manualKey := key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "manual"))
	filterKey := key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))
	return ModeEntry{
		Update:     (*Component).updateSDKProfilePicker,
		PromptView: (*Component).sdkProfilePickerPromptView,
		SetSize: func(c *Component, w, h int) {
			c.Table.SDKProfileFlow.Tbl.SetSize(w, h)
			c.Table.SDKProfileFlow.Tbl.SetColumns(c.Table.sdkProfileColumns())
		},
		HelpBindings: func(c *Component, _ Host) []key.Binding {
			return []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down, c.Session.Keys.Select, manualKey, filterKey, appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks, c.Session.Keys.Back}
		},
		HelpLayout: func(c *Component, _ Host) appkeys.HelpLayout {
			return appkeys.HelpLayout{
				Header: []key.Binding{manualKey, filterKey},
				Footer: tableFooter(c, true, false, true),
			}
		},
		TextEntry:     func(c *Component) bool { return c.Table.SDKProfileFlow.Filter.Active() },
		LoadingStatus: (*Component).sdkProfilesLoadingStatus,
	}
}

func (c *Component) sdkProfilesLoadingStatus() string {
	s := &c.Table
	if !s.SDKProfileFlow.Load.Active() {
		return ""
	}
	return s.SDKProfileFlow.Load.Summary("SDK profiles")
}

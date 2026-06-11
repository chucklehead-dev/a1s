package main

import (
	tea "charm.land/bubbletea/v2"
	"github.com/chucklehead-dev/a1s/internal/config"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
)

// contextTableReturn remembers the screen to restore when the context table
// closes. Captured by whoever routes INTO the table (openContextTable, or a
// flow that interposes the table mid-journey) and consumed exactly once by
// backFromContextTable.
type contextTableReturn struct {
	state screen
	set   bool
}

func (r *contextTableReturn) capture(s screen) {
	r.state = s
	r.set = true
}

// consume returns the captured screen and clears it, reporting whether one was
// set.
func (r *contextTableReturn) consume() (screen, bool) {
	s, ok := r.state, r.set
	*r = contextTableReturn{}
	return s, ok
}

func (m *model) openContextTable(kind contexts.TableKind) tea.Cmd {
	if m.state != screenContextTable {
		m.contextTableReturn.capture(m.state)
	}
	m.setScreen(screenContextTable)
	m.setOverlay(overlayNone)
	m.status = ""
	return m.contexts.OpenTable(m, kind)
}

func (m *model) clearActiveContextAfterDelete() {
	m.activeTarget = config.ScopeRef{}
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""
	m.activeGroupMembers = nil
	m.browseRegionScopeID = ""
	m.aws = nil
	m.streams.StopWatch()
	m.groupBrowse.listingErrors = nil
	m.groupBrowse.pageLoads = 0
	m.setScopeAccent("") // deactivation restores the theme accent
	m.setScreen(screenResourceType)
	m.spinnerActive = false
}

func (m *model) persistCreds() error {
	if m.store == nil {
		return nil
	}
	return m.store.Creds.Save(m.contexts.Creds)
}

func cloneCredsApp(in config.Creds) config.Creds {
	out := config.Creds{}
	if in.SSORegistrations != nil {
		out.SSORegistrations = make(map[config.CredentialID]config.SSOCreds, len(in.SSORegistrations))
		for id, creds := range in.SSORegistrations {
			out.SSORegistrations[id] = creds
		}
	}
	return out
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

func credentialAlias(m *model, id config.CredentialID) string {
	return m.contexts.CredentialAlias(id)
}

func resourceContextAlias(m *model, id config.RegionScopeID) string {
	return m.contexts.RegionScopeAlias(id)
}

func groupContextAlias(m *model, id config.GroupScopeID) string {
	return m.contexts.GroupScopeAlias(id)
}

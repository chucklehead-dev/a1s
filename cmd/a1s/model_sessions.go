package main

// SSM instance-session entry point: the list-row `!` hotkey on
// AWS::EC2::Instance rows. The SSM client resolves through the row's origin
// scope (group rows verify and start through their member region, never the
// group); the modal flow, stale guards, and the session-manager-plugin
// ExecProcess handoff live in internal/app/sessions.

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// sessionAvailable reports whether the selected list row can open the SSM
// session modal: browsing AWS::EC2::Instance with a row selected.
func (m *model) sessionAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != sessions.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openSessionModal opens the session-kind picker for the selected instance.
// A missing session-manager-plugin degrades to a status install hint before
// anything else happens.
func (m *model) openSessionModal() tea.Cmd {
	if !m.sessionAvailable() {
		return nil
	}
	pluginPath, ok := sessions.LookPlugin()
	if !ok {
		m.status = sessions.InstallHint
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	api, err := m.ssmSessionsForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open SSM session", err, m.resourceErrorFields("StartSession", m.aws.typeName, ref.Scope)...)
		return nil
	}
	origin := m.originForScope(ref.Scope)
	target := sessions.Target{
		InstanceID: ref.Identifier,
		ScopeLabel: strings.TrimSpace(origin.Context + " " + origin.Region),
		RoleLabel:  origin.Identity,
		Region:     origin.Region,
		Profile:    m.ssmProfileForScope(ref.Scope),
	}
	open := m.sessions.OpenModal(m, target, api, pluginPath)
	m.setOverlay(overlaySession)
	return open
}

// ssmProfileForScope resolves the source AWS profile name handed to
// session-manager-plugin: the origin scope's credential when it is an SDK
// profile, "" otherwise (the plugin only uses it to re-issue StartSession on
// reconnect; non-profile credentials cannot be named to it).
func (m *model) ssmProfileForScope(scope browseScope) string {
	scope = scope.WithFallback(m.browseScope())
	var credID config.CredentialID
	if id := scope.RegionID; id != "" {
		if rt := m.resourceRuntimeByID(id); rt != nil {
			credID = rt.Context.CredentialID
		} else if rc, ok := m.contexts.Index.RegionScopes[id]; ok {
			credID = rc.CredentialID
		}
	} else if m.activeRegionScope != nil {
		credID = m.activeRegionScope.Context.CredentialID
	}
	if cred, ok := m.contexts.Index.Credentials[credID]; ok &&
		cred.Provider == config.CredentialProviderSDKProfile && cred.SDKProfile != nil {
		return cred.SDKProfile.Profile
	}
	return ""
}

// sessionHelpBindings is the list screen's session hotkey for the help
// header, present only while browsing EC2 instances.
func (m *model) sessionHelpBindings() []key.Binding {
	if m.aws == nil || m.aws.typeName != sessions.TargetTypeName {
		return nil
	}
	return []key.Binding{m.browse.Session.Keys.Session}
}

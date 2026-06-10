package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) openDeletePrompt(m *model) tea.Cmd {
	plan := s.buildDeletePlan(m)
	if plan.empty() {
		m.status = "⚠ no credential or scope selected to delete"
		return nil
	}
	plan.finish(m)
	s.mode = contextTableModeDeletePrompt
	s.deletePlan = plan
	m.status = ""
	return nil
}

func (s *contextTableScreen) updateDeletePrompt(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return s.submitContextDelete(m)
		case "esc":
			s.mode = contextTableModeTable
			s.deletePlan = contextDeletePlan{}
			m.status = "credential/scope deletion cancelled"
			return nil
		}
	}
	return nil
}

func (s *contextTableScreen) deletePromptView() string {
	lines := []string{
		errStyle.Render("⚠ Delete Credentials/Scopes"),
		"",
		"This permanently removes the listed credential and scope configuration.",
		"",
	}
	lines = append(lines, s.deletePlan.lines...)
	lines = append(lines, "", dimStyle.Render("enter delete | esc cancel"))
	return strings.Join(lines, "\n")
}

func (s *contextTableScreen) submitContextDelete(m *model) tea.Cmd {
	plan := s.deletePlan
	if plan.empty() {
		return nil
	}
	// The delete plan touches m.contexts.Creds too, which applyConfigMutation does not
	// snapshot — restore those alongside the config on validation failure.
	oldCreds := cloneCreds(m.contexts.Creds)
	deletedSSORegistrations := deletedSSORegistrationIDs(m.cfg, plan)
	var removedActive bool
	var modifiedActiveGroup bool
	if issues := m.applyConfigMutation(func(cfg *config.Config) {
		removedActive, modifiedActiveGroup = applyContextDeletePlan(cfg, &m.contexts.Creds, plan)
	}); len(issues) > 0 {
		m.contexts.Creds = oldCreds
		m.status = "⚠ could not delete credentials/scopes: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	if len(deletedSSORegistrations) > 0 {
		if err := m.persistCreds(); err != nil {
			m.status = "⚠ credentials/scopes deleted but credentials save failed: " + err.Error()
		}
	}
	for _, id := range deletedSSORegistrations {
		_ = m.scopeStore.DeleteAccountRoles(string(id))
	}
	for id := range plan.credentialIDs {
		_ = m.scopeStore.DeleteCredentialRegions(string(id))
	}
	s.mode = contextTableModeTable
	s.deletePlan = contextDeletePlan{}
	cmd := s.finishContextDelete(m, plan.kind, removedActive, modifiedActiveGroup)
	if m.status == "" {
		m.status = "deleted credential/scope configuration"
	}
	return cmd
}

func deletedSSORegistrationIDs(cfg config.Config, plan contextDeletePlan) []config.CredentialID {
	out := make([]config.CredentialID, 0)
	for _, credential := range cfg.Credentials {
		if credential.Provider != config.CredentialProviderSSORegistration {
			continue
		}
		if _, deleted := plan.credentialIDs[credential.ID]; deleted {
			out = append(out, credential.ID)
		}
	}
	return out
}

func (s *contextTableScreen) finishContextDelete(m *model, kind contextTableKind, removedActive, modifiedActiveGroup bool) tea.Cmd {
	_ = s.open(m, kind)
	if removedActive {
		m.clearActiveContextAfterDelete()
		return m.resourceType.showCommands(m)
	}
	if modifiedActiveGroup && m.activeGroupScopeID != "" && m.aws != nil && strings.TrimSpace(m.aws.typeName) != "" {
		delete(m.browse.Session.ListCache, m.listKey(m.aws.typeName))
		cmd, _ := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(m.activeGroupScopeID)}, m.aws.typeName, false)
		return cmd
	}
	return nil
}

func (m *model) clearActiveContextAfterDelete() {
	m.activeTarget = config.ScopeRef{}
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""
	m.activeGroupMembers = nil
	m.browseRegionScopeID = ""
	m.aws = nil
	m.groupBrowse.listingErrors = nil
	m.groupBrowse.pageLoads = 0
	m.state = screenResourceType
	m.spinnerActive = false
}

func (m *model) persistCreds() error {
	if m.store == nil {
		return nil
	}
	return m.store.Creds.Save(m.contexts.Creds)
}

func cloneCreds(in config.Creds) config.Creds {
	out := config.Creds{}
	if in.SSORegistrations != nil {
		out.SSORegistrations = make(map[config.CredentialID]config.SSOCreds, len(in.SSORegistrations))
		for id, creds := range in.SSORegistrations {
			out.SSORegistrations[id] = creds
		}
	}
	return out
}

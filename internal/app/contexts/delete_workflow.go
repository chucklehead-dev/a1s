package contexts

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (c *Component) openDeletePrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	plan := c.buildDeletePlan(h)
	if plan.empty() {
		h.SetStatus("⚠ no credential or scope selected to delete")
		return nil
	}
	plan.finish(c, h)
	s.Mode = TableModeDeletePrompt
	s.DeletePlan = plan
	h.SetStatus("")
	return nil
}

func (c *Component) updateDeletePrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return c.submitContextDelete(h)
		case "esc":
			s.Mode = TableModeTable
			s.DeletePlan = DeletePlan{}
			h.SetStatus("credential/scope deletion cancelled")
			return nil
		}
	}
	return nil
}

func (c *Component) deletePromptView() string {
	s := &c.Table
	lines := []string{
		c.Session.Styles.Err.Render("⚠ Delete Credentials/Scopes"),
		"",
		"This permanently removes the listed credential and scope configuration.",
		"",
	}
	lines = append(lines, s.DeletePlan.Lines...)
	lines = append(lines, "", c.Session.Styles.Dim.Render("enter delete | esc cancel"))
	return strings.Join(lines, "\n")
}

func (c *Component) submitContextDelete(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	plan := s.DeletePlan
	if plan.empty() {
		return nil
	}
	// The delete plan touches c.Creds too, which applyConfigMutation does not
	// snapshot — restore those alongside the config on validation failure.
	oldCreds := cloneCreds(c.Creds)
	deletedSSORegistrations := deletedSSORegistrationIDs((*h.Config()), plan)
	var removedActive bool
	var modifiedActiveGroup bool
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		removedActive, modifiedActiveGroup = applyContextDeletePlan(cfg, &c.Creds, plan)
	}); len(issues) > 0 {
		c.Creds = oldCreds
		h.SetStatus("⚠ could not delete credentials/scopes: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	if len(deletedSSORegistrations) > 0 {
		if err := h.SaveCreds(c.Creds); err != nil {
			h.SetStatus("⚠ credentials/scopes deleted but credentials save failed: " + err.Error())
		}
	}
	for _, id := range deletedSSORegistrations {
		_ = c.Session.ScopeCache.DeleteAccountRoles(string(id))
	}
	for id := range plan.CredentialIDs {
		_ = c.Session.ScopeCache.DeleteCredentialRegions(string(id))
	}
	s.Mode = TableModeTable
	s.DeletePlan = DeletePlan{}
	cmd := c.finishContextDelete(h, plan.Kind, removedActive, modifiedActiveGroup)
	if h.Status() == "" {
		h.SetStatus("deleted credential/scope configuration")
	}
	return cmd
}

func deletedSSORegistrationIDs(cfg config.Config, plan DeletePlan) []config.CredentialID {
	out := make([]config.CredentialID, 0)
	for _, credential := range cfg.Credentials {
		if credential.Provider != config.CredentialProviderSSORegistration {
			continue
		}
		if _, deleted := plan.CredentialIDs[credential.ID]; deleted {
			out = append(out, credential.ID)
		}
	}
	return out
}

func (c *Component) finishContextDelete(h Host, kind TableKind, removedActive, modifiedActiveGroup bool) tea.Cmd {
	_ = c.open(h, kind)
	return h.FinishScopeDelete(removedActive, modifiedActiveGroup)
}

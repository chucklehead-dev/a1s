package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/chucklehead-dev/a1s/internal/config"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
)

// TRANSITIONAL: the SSO registration modal is the one table mode whose
// handlers still live app-side (they cross into the credential prompt and
// encryption gate, which move in the next slice). It registers here with the
// FINAL mode signatures — *model passed as contexts.Host — so the package's
// dispatch needs no special case; the final carve slice moves the handlers
// in-package and deletes this file.
func init() {
	contexts.RegisterMode(contexts.TableModeSSORegistrationModal, contexts.ModeEntry{
		Update: func(_ *contexts.Component, h contexts.Host, msg tea.Msg) tea.Cmd {
			return updateSSORegistrationModal(h.(*model), msg)
		},
		PromptView: func(_ *contexts.Component, h contexts.Host) string {
			return ssoRegistrationModalView(h.(*model))
		},
		HelpBindings: func(c *contexts.Component, _ contexts.Host) []key.Binding {
			return []key.Binding{
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
				key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
				c.Session.Keys.Back,
			}
		},
		HelpLayout: func(c *contexts.Component, _ contexts.Host) appkeys.HelpLayout {
			return appkeys.HelpLayout{
				Header: []key.Binding{
					key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
					key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
				},
				Footer: []key.Binding{c.Session.Keys.Back},
			}
		},
	})
}

// installContextsHooks wires the transitional auth-family hooks (deleted with
// the file above once the family moves in-package).
func (m *model) installContextsHooks() {
	m.contexts.OpenSSORegistrationModalHook = func(h contexts.Host, id config.CredentialID) tea.Cmd {
		return openSSORegistrationModal(h.(*model), id)
	}
	m.contexts.PersistSsoCredsHook = func(h contexts.Host, id config.CredentialID, creds config.SSOCreds) {
		h.(*model).persistSsoCreds(id, creds)
	}
	m.contexts.RegisterAndAuthorizeHook = func(h contexts.Host) tea.Cmd {
		return registerAndAuthorizeSSORegistration(h.(*model))
	}
	m.contexts.OpenRegionLoadChallengeHook = func(h contexts.Host, err error, credentialID config.CredentialID) bool {
		return h.(*model).openCredentialChallengePrompt(err, credentialChallengeRetry{
			kind:         credentialRetryResourceRegions,
			credentialID: credentialID,
		})
	}
}

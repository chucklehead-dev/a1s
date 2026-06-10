package main

import (
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// deviceAuthScreen displays the verification URL and polls in the background
// until the user authorizes the device (or it times out).
type deviceAuthScreen struct {
	verificationURI string
	params          deviceAuthParams
}

func newDeviceAuthScreen() deviceAuthScreen { return deviceAuthScreen{} }

// setSize is a no-op: the device-auth view is a short fixed block that does not
// depend on the available size.
func (s *deviceAuthScreen) setSize(w, h int) {}

func (s *deviceAuthScreen) update(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case deviceAuthStartedMsg:
		client := m.activeDeviceAuthClient()
		if client == nil {
			m.status = "⚠ device authorization client is not configured"
			m.spinnerActive = false
			return nil
		}
		s.verificationURI = msg.verificationURIComplete
		s.params = deviceAuthParams{
			region:       client.region,
			clientID:     msg.clientID,
			clientSecret: msg.clientSecret,
			deviceCode:   msg.deviceCode,
			interval:     time.Duration(max(msg.interval, 1)) * time.Second,
			deadline:     deviceDeadline(msg.expiresIn),
		}
		// Record registration so token refresh later doesn't need re-register.
		client.setRegistration(msg.clientID, msg.clientSecret, msg.registrationExpires)
		if err := m.persistDeviceAuthRegistration(msg); err != nil {
			m.status = "⚠ " + err.Error()
		}
		return pollTokenCmd(s.params, client.oidc)

	case authPollMsg:
		client := m.activeDeviceAuthClient()
		if client == nil {
			m.status = "⚠ device authorization client is not configured"
			m.spinnerActive = false
			return nil
		}
		return pollTokenCmd(s.params, client.oidc)

	case authCompleteMsg:
		client := m.activeDeviceAuthClient()
		if client == nil {
			m.status = "⚠ device authorization client is not configured"
			m.spinnerActive = false
			return nil
		}
		client.setToken(msg.accessToken, msg.refreshToken, msg.tokenExpires)
		if m.deviceAuthSSORegistrationID != "" {
			return m.completeSSORegistrationDeviceAuth(msg)
		}
		m.status = "⚠ device authorization is not attached to an SSO registration"
		m.spinnerActive = false
		return nil

	case authTimeoutMsg:
		if m.deviceAuthSSORegistrationID != "" {
			return m.cancelSSORegistrationDeviceAuth("⚠ device authorization expired — try again")
		}
		m.spinnerActive = false
		m.status = "⚠ device authorization expired — try again"
		m.deviceAuthSso = nil
		m.deviceAuthReturnState = 0
		m.propagateSize()
		return nil

	case tea.KeyPressMsg:
		if msg.String() == "esc" {
			m.spinnerActive = false
			if m.deviceAuthSSORegistrationID != "" {
				return m.cancelSSORegistrationDeviceAuth("device authorization cancelled")
			}
			return m.goBack()
		}
	}
	return nil
}

func (m *model) activeDeviceAuthClient() *ssoClient {
	if m.deviceAuthSso != nil {
		return m.deviceAuthSso
	}
	return nil
}

func (m *model) persistDeviceAuthRegistration(msg deviceAuthStartedMsg) error {
	if m.deviceAuthSSORegistrationID != "" {
		return m.persistSSORegistrationClientMaterial(m.deviceAuthSSORegistrationID, msg.clientID, msg.clientSecret, msg.registrationExpires)
	}
	return nil
}

func (m *model) completeSSORegistrationDeviceAuth(msg authCompleteMsg) tea.Cmd {
	id := m.deviceAuthSSORegistrationID
	if err := m.updateCreds(func(c *config.Creds) {
		if c.SSORegistrations == nil {
			c.SSORegistrations = make(map[config.CredentialID]config.SSOCreds)
		}
		sso := c.SSORegistrations[id]
		sso.AccessToken = msg.accessToken
		sso.RefreshToken = msg.refreshToken
		sso.TokenExpires = msg.tokenExpires
		c.SSORegistrations[id] = sso
	}); err != nil {
		m.status = "⚠ " + err.Error()
	}
	m.syncContextResolverCreds()
	if m.credentialPrompt.awaitingSsoAuth {
		return m.completeCredentialPromptSsoAuthorization("authorized SSO registration " + credentialAlias(m, id))
	}
	return m.returnToSSORegistrationCredential("authorized SSO registration " + credentialAlias(m, id))
}

func (m *model) syncContextResolverCreds() {
	if m.contextRuntime == nil {
		return
	}
	m.contextRuntime.resolved = map[config.RegionScopeID]*resourceContextRuntime{}
	if resolver, ok := m.contextRuntime.resolver.(*contextCredentialResolver); ok {
		resolver.syncCreds(m.creds)
	}
}

func (m *model) persistSsoCreds(id config.CredentialID, creds config.SSOCreds) {
	if id == "" || creds.AccessToken == "" {
		return
	}
	if err := m.updateCreds(func(c *config.Creds) {
		if c.SSORegistrations == nil {
			c.SSORegistrations = make(map[config.CredentialID]config.SSOCreds)
		}
		c.SSORegistrations[id] = creds
	}); err != nil {
		m.status = "⚠ " + err.Error()
		return
	}
	m.syncContextResolverCreds()
}

func (m *model) cancelSSORegistrationDeviceAuth(status string) tea.Cmd {
	if m.credentialPrompt.awaitingSsoAuth {
		return m.cancelCredentialPromptSsoAuthorization(status)
	}
	return m.returnToSSORegistrationCredential(status)
}

func (m *model) returnToSSORegistrationCredential(status string) tea.Cmd {
	m.spinnerActive = false
	returnState := m.deviceAuthReturnState
	if returnState == screenDeviceAuth {
		returnState = screenResourceList
	}
	m.contextTableReturnState = returnState
	m.contextTableReturnSet = true
	m.state = screenContextTable
	m.overlay = overlayNone
	m.deviceAuthSso = nil
	m.deviceAuthSSORegistrationID = ""
	m.deviceAuthReturnState = 0
	m.status = status
	m.propagateSize()
	return m.contextTable.open(m, contextTableCredentials)
}

// helpBindings advertises only esc (cancel the wait and step back); the device
// is authorized in the browser, so there is no in-TUI nav/select here, and the
// browser hotkeys (a/g/s/c, ':', refresh) are gated to no-ops by handleGlobalKeys
// on this screen. help is unioned in by helpKeyMap (rendered in shellFooter).
func (s *deviceAuthScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.keys.Back}
}

func (s *deviceAuthScreen) view(m *model) string {
	title := accentStyle.Render("Authorize a1s")
	spin := m.spinner.View()
	instructions := "Open the following URL in your browser to authorize this device:"
	uri := lipgloss.NewStyle().Bold(true).Render(s.verificationURI)
	waiting := dimStyle.Render(spin + " waiting for authorization…")
	return lipgloss.JoinVertical(lipgloss.Left,
		title, "",
		instructions, "",
		uri, "",
		waiting,
	)
}

package main

import (
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func openSSORegistrationModal(m *model, id config.CredentialID) tea.Cmd {
	s := &m.contexts.Table
	_ = s
	credential, ok := m.contexts.Index.Credentials[id]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		m.status = "⚠ unknown SSO registration credential: " + string(id)
		return nil
	}
	s.Mode = contextTableModeSSORegistrationModal
	s.SSORegistrationID = id
	s.SSORegistration = newSSORegistrationClient(*credential.SSORegistration, m.contexts.Creds.SSORegistrations[id])
	s.SSOAuthURI = ""
	s.SSOAuthParams = deviceAuthParams{}
	s.SSOAuthWaiting = false
	s.SSOAuthErr = ""
	m.status = ""
	return nil
}

func updateSSORegistrationModal(m *model, msg tea.Msg) tea.Cmd {
	s := &m.contexts.Table
	_ = s
	switch msg := msg.(type) {
	case ssoRegistrationRegisteredMsg:
		if s.SSORegistration == nil || s.SSORegistrationID == "" {
			return nil
		}
		s.SSORegistration.SetRegistration(msg.ClientID, msg.ClientSecret, msg.RegistrationExpires)
		if err := m.persistSSORegistrationClient(s.SSORegistrationID, msg); err != nil {
			s.SSOAuthErr = err.Error()
			m.status = "⚠ " + err.Error()
			return nil
		}
		m.syncContextResolverCreds()
		s.SSOAuthErr = ""
		m.spinnerActive = false
		m.status = "registered SSO registration " + credentialAlias(m, s.SSORegistrationID)
		return nil
	case deviceAuthStartedMsg:
		if s.SSORegistration == nil || s.SSORegistrationID == "" {
			return nil
		}
		s.SSORegistration.SetRegistration(msg.ClientID, msg.ClientSecret, msg.RegistrationExpires)
		if err := m.persistSSORegistrationClientMaterial(s.SSORegistrationID, msg.ClientID, msg.ClientSecret, msg.RegistrationExpires); err != nil {
			s.SSORegistration = nil
			s.SSOAuthURI = ""
			s.SSOAuthParams = deviceAuthParams{}
			s.SSOAuthWaiting = false
			s.SSOAuthErr = err.Error()
			m.spinnerActive = false
			m.status = "⚠ " + err.Error()
			return nil
		}
		m.syncContextResolverCreds()
		s.SSOAuthURI = msg.VerificationURIComplete
		s.SSOAuthParams = deviceAuthParams{
			Region:       s.SSORegistration.Region(),
			ClientID:     msg.ClientID,
			ClientSecret: msg.ClientSecret,
			DeviceCode:   msg.DeviceCode,
			Interval:     time.Duration(max(msg.Interval, 1)) * time.Second,
			Deadline:     deviceDeadline(msg.ExpiresIn),
		}
		s.SSOAuthWaiting = true
		s.SSOAuthErr = ""
		m.spinnerActive = true
		return contexts.PollTokenCmd(s.SSOAuthParams, s.SSORegistration)
	case authPollMsg:
		if s.SSOAuthWaiting && s.SSORegistration != nil {
			return contexts.PollTokenCmd(s.SSOAuthParams, s.SSORegistration)
		}
		return nil
	case authCompleteMsg:
		if s.SSORegistration == nil || s.SSORegistrationID == "" {
			return nil
		}
		s.SSORegistration.SetToken(msg.AccessToken, msg.RefreshToken, msg.TokenExpires)
		if err := m.persistSSORegistrationToken(s.SSORegistrationID, msg); err != nil {
			s.SSOAuthErr = err.Error()
			m.status = "⚠ " + err.Error()
			return nil
		}
		m.syncContextResolverCreds()
		s.SSOAuthWaiting = false
		s.SSOAuthURI = ""
		s.SSOAuthParams = deviceAuthParams{}
		s.SSOAuthErr = ""
		m.spinnerActive = false
		if m.credentialPrompt.awaitingSsoAuth {
			return m.completeCredentialPromptSsoAuthorization("authorized SSO registration " + credentialAlias(m, s.SSORegistrationID))
		}
		m.status = "authorized SSO registration " + credentialAlias(m, s.SSORegistrationID)
		return nil
	case authTimeoutMsg:
		s.SSOAuthWaiting = false
		s.SSOAuthErr = "device authorization expired; try again"
		m.spinnerActive = false
		return nil
	case errMsg:
		s.SSOAuthWaiting = false
		s.SSOAuthErr = awserror.Format(msg.err)
		m.spinnerActive = false
		return nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc":
			if m.credentialPrompt.awaitingSsoAuth {
				return m.cancelCredentialPromptSsoAuthorization("SSO authorization cancelled")
			}
			s.Mode = contextTableModeTable
			s.SSORegistrationID = ""
			s.SSORegistration = nil
			s.SSOAuthURI = ""
			s.SSOAuthWaiting = false
			s.SSOAuthErr = ""
			m.spinnerActive = false
			_ = m.contexts.OpenTable(m, contextTableCredentials)
			m.status = "SSO registration closed"
			return nil
		case "r":
			return registerSSORegistration(m)
		case "a":
			return authorizeSSORegistration(m)
		}
	}
	return nil
}

func registerSSORegistration(m *model) tea.Cmd {
	s := &m.contexts.Table
	_ = s
	if !m.credentialEncryptionReady() {
		return m.encryptionPrompt.open(m, credentialEncryptionRegisterSSO)
	}
	client := ensureSSORegistrationClient(m)
	if client == nil {
		return nil
	}
	s.SSOAuthErr = ""
	m.status = "registering SSO registration " + credentialAlias(m, s.SSORegistrationID)
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, registerSSOClientCmd(client))
}

func registerAndAuthorizeSSORegistration(m *model) tea.Cmd {
	s := &m.contexts.Table
	_ = s
	if !m.credentialEncryptionReady() {
		return m.encryptionPrompt.open(m, credentialEncryptionRegisterAndAuthorizeSSO)
	}
	client := ensureSSORegistrationClient(m)
	if client == nil {
		return nil
	}
	s.SSOAuthErr = ""
	s.SSOAuthURI = ""
	s.SSOAuthWaiting = false
	m.status = "starting SSO authorization for " + credentialAlias(m, s.SSORegistrationID)
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, registerAndStartDeviceAuthCmd(client))
}

func authorizeSSORegistration(m *model) tea.Cmd {
	s := &m.contexts.Table
	_ = s
	if !m.credentialEncryptionReady() {
		return m.encryptionPrompt.open(m, credentialEncryptionAuthorizeSSO)
	}
	client := ensureSSORegistrationClient(m)
	if client == nil {
		return nil
	}
	if !client.ClientRegistrationValidAt(time.Now()) {
		s.SSOAuthErr = "register this SSO registration before authorizing it"
		m.status = "⚠ register this SSO registration before authorizing it"
		return nil
	}
	s.SSOAuthErr = ""
	s.SSOAuthURI = ""
	s.SSOAuthWaiting = false
	m.status = "starting SSO authorization for " + credentialAlias(m, s.SSORegistrationID)
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, authorizeSSOClientCmd(client))
}

func ensureSSORegistrationClient(m *model) *ssoClient {
	s := &m.contexts.Table
	_ = s
	if s.SSORegistration != nil {
		return s.SSORegistration
	}
	credential, ok := m.contexts.Index.Credentials[s.SSORegistrationID]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		m.status = "⚠ unknown SSO registration credential: " + string(s.SSORegistrationID)
		return nil
	}
	s.SSORegistration = newSSORegistrationClient(*credential.SSORegistration, m.contexts.Creds.SSORegistrations[s.SSORegistrationID])
	return s.SSORegistration
}

func (m *model) persistSSORegistrationClient(id config.CredentialID, msg ssoRegistrationRegisteredMsg) error {
	return m.persistSSORegistrationClientMaterial(id, msg.ClientID, msg.ClientSecret, msg.RegistrationExpires)
}

func (m *model) persistSSORegistrationClientMaterial(id config.CredentialID, clientID, clientSecret string, registrationExpires time.Time) error {
	return m.updateCreds(func(c *config.Creds) {
		if c.SSORegistrations == nil {
			c.SSORegistrations = make(map[config.CredentialID]config.SSOCreds)
		}
		sso := c.SSORegistrations[id]
		sso.ClientID = clientID
		sso.ClientSecret = clientSecret
		sso.RegistrationExpires = registrationExpires
		c.SSORegistrations[id] = sso
	})
}

func (m *model) persistSSORegistrationToken(id config.CredentialID, msg authCompleteMsg) error {
	return m.updateCreds(func(c *config.Creds) {
		if c.SSORegistrations == nil {
			c.SSORegistrations = make(map[config.CredentialID]config.SSOCreds)
		}
		sso := c.SSORegistrations[id]
		sso.AccessToken = msg.AccessToken
		sso.RefreshToken = msg.RefreshToken
		sso.TokenExpires = msg.TokenExpires
		c.SSORegistrations[id] = sso
	})
}

func ssoRegistrationModalView(m *model) string {
	s := &m.contexts.Table
	_ = s
	id := s.SSORegistrationID
	credential, ok := m.contexts.Index.Credentials[id]
	if !ok || credential.SSORegistration == nil {
		return errStyle.Render("⚠ unknown SSO registration credential")
	}
	creds := m.contexts.Creds.SSORegistrations[id]
	clientID := firstNonEmpty(creds.ClientID, "unregistered")
	lines := []string{
		accentStyle.Render("SSO Registration"),
		"",
		dimStyle.Render("Alias"),
		credentialAlias(m, id),
		"",
		dimStyle.Render("Credential ID"),
		string(id),
		"",
		dimStyle.Render("Start URL"),
		credential.SSORegistration.StartURL,
		"",
		dimStyle.Render("Region"),
		credential.SSORegistration.Region,
		"",
		dimStyle.Render("Client ID"),
		clientID,
		"",
		dimStyle.Render("Registration"),
		credentialExpiryStatus(creds.ClientRegistrationValid(), creds.RegistrationExpires),
		"",
		dimStyle.Render("Authorization"),
		credentialExpiryStatus(creds.TokenValid(), creds.TokenExpires),
	}
	if s.SSOAuthErr != "" {
		lines = append(lines, "", errStyle.Render("⚠ "+s.SSOAuthErr))
	}
	if s.SSOAuthURI != "" {
		waiting := dimStyle.Render("waiting for authorization...")
		if s.SSOAuthWaiting {
			waiting = dimStyle.Render(m.spinner.View() + " waiting for authorization...")
		}
		lines = append(lines, "", dimStyle.Render("Authorization URL"), s.SSOAuthURI, "", waiting)
	}
	lines = append(lines, "", dimStyle.Render("r register/reregister | a authorize | esc close"))
	return strings.Join(lines, "\n")
}

func credentialExpiryStatus(valid bool, expires time.Time) string {
	state := "missing"
	if valid {
		state = "valid"
	} else if !expires.IsZero() {
		state = "expired"
	}
	if expires.IsZero() {
		return state
	}
	return fmt.Sprintf("%s, expires %s", state, expires.Format(time.RFC3339))
}

// syncContextResolverCreds and persistSsoCreds live here with the modal that
// owns SSO credential persistence (relocated from the deleted full-screen
// device-auth surface; the SSO role flow also persists through them).
func (m *model) syncContextResolverCreds() {
	m.contexts.SyncResolverCreds()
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

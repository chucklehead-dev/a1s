package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) submitSSOContext(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.sso.Value(contextSSOAliasField))
	startURL := strings.TrimSpace(s.forms.sso.Value(contextSSOStartURLField))
	region := strings.TrimSpace(s.forms.sso.Value(contextSSORegionField))
	if alias == "" {
		m.status = "⚠ SSO registration alias is required"
		return nil
	}
	if credentialAliasExists(m.cfg, alias) {
		m.status = "⚠ credential alias already exists: " + alias
		return nil
	}
	if !validStartURL(startURL) {
		m.status = "⚠ SSO start URL must be https://…"
		return nil
	}
	if region == "" {
		m.status = "⚠ SSO region is required"
		return nil
	}
	id := newCredentialID(alias, m.cfg)
	credential := config.Credential{
		ID:       id,
		Alias:    alias,
		Provider: config.CredentialProviderSSORegistration,
		SSORegistration: &config.SSORegistrationCredentialProvider{
			StartURL: startURL,
			Region:   region,
		},
	}
	m.cfg.Credentials = append(m.cfg.Credentials, credential)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:len(m.cfg.Credentials)-1]
		m.status = "⚠ could not create SSO registration: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.forms.sso.Blur()
	_ = s.open(m, contextTableCredentials)
	m.status = "created SSO registration credential " + alias
	if cmd := s.openSSORegistrationModal(m, id); cmd != nil {
		return cmd
	}
	return s.registerAndAuthorizeSSORegistration(m)
}

func validStartURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func (s *contextTableScreen) openSSORegistrationModal(m *model, id config.CredentialID) tea.Cmd {
	credential, ok := m.contextIndex.Credentials[id]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		m.status = "⚠ unknown SSO registration credential: " + string(id)
		return nil
	}
	s.mode = contextTableModeSSORegistrationModal
	s.ssoRegistrationID = id
	s.ssoRegistration = newSSORegistrationClient(*credential.SSORegistration, m.creds.SSORegistrations[id])
	s.ssoAuthURI = ""
	s.ssoAuthParams = deviceAuthParams{}
	s.ssoAuthWaiting = false
	s.ssoAuthErr = ""
	m.status = ""
	return nil
}

func (s *contextTableScreen) updateSSORegistrationModal(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case ssoRegistrationRegisteredMsg:
		if s.ssoRegistration == nil || s.ssoRegistrationID == "" {
			return nil
		}
		s.ssoRegistration.setRegistration(msg.clientID, msg.clientSecret, msg.registrationExpires)
		if err := m.persistSSORegistrationClient(s.ssoRegistrationID, msg); err != nil {
			s.ssoAuthErr = err.Error()
			m.status = "⚠ " + err.Error()
			return nil
		}
		m.syncContextResolverCreds()
		s.ssoAuthErr = ""
		m.spinnerActive = false
		m.status = "registered SSO registration " + credentialAlias(m, s.ssoRegistrationID)
		return nil
	case deviceAuthStartedMsg:
		if s.ssoRegistration == nil || s.ssoRegistrationID == "" {
			return nil
		}
		s.ssoRegistration.setRegistration(msg.clientID, msg.clientSecret, msg.registrationExpires)
		if err := m.persistSSORegistrationClientMaterial(s.ssoRegistrationID, msg.clientID, msg.clientSecret, msg.registrationExpires); err != nil {
			s.ssoRegistration = nil
			s.ssoAuthURI = ""
			s.ssoAuthParams = deviceAuthParams{}
			s.ssoAuthWaiting = false
			s.ssoAuthErr = err.Error()
			m.spinnerActive = false
			m.status = "⚠ " + err.Error()
			return nil
		}
		m.syncContextResolverCreds()
		s.ssoAuthURI = msg.verificationURIComplete
		s.ssoAuthParams = deviceAuthParams{
			region:       s.ssoRegistration.region,
			clientID:     msg.clientID,
			clientSecret: msg.clientSecret,
			deviceCode:   msg.deviceCode,
			interval:     time.Duration(max(msg.interval, 1)) * time.Second,
			deadline:     deviceDeadline(msg.expiresIn),
		}
		s.ssoAuthWaiting = true
		s.ssoAuthErr = ""
		m.spinnerActive = true
		return pollTokenCmd(s.ssoAuthParams, s.ssoRegistration.oidc)
	case authPollMsg:
		if s.ssoAuthWaiting && s.ssoRegistration != nil {
			return pollTokenCmd(s.ssoAuthParams, s.ssoRegistration.oidc)
		}
		return nil
	case authCompleteMsg:
		if s.ssoRegistration == nil || s.ssoRegistrationID == "" {
			return nil
		}
		s.ssoRegistration.setToken(msg.accessToken, msg.refreshToken, msg.tokenExpires)
		if err := m.persistSSORegistrationToken(s.ssoRegistrationID, msg); err != nil {
			s.ssoAuthErr = err.Error()
			m.status = "⚠ " + err.Error()
			return nil
		}
		m.syncContextResolverCreds()
		s.ssoAuthWaiting = false
		s.ssoAuthURI = ""
		s.ssoAuthParams = deviceAuthParams{}
		s.ssoAuthErr = ""
		m.spinnerActive = false
		if m.credentialPrompt.awaitingSsoAuth {
			return m.completeCredentialPromptSsoAuthorization("authorized SSO registration " + credentialAlias(m, s.ssoRegistrationID))
		}
		m.status = "authorized SSO registration " + credentialAlias(m, s.ssoRegistrationID)
		return nil
	case authTimeoutMsg:
		s.ssoAuthWaiting = false
		s.ssoAuthErr = "device authorization expired; try again"
		m.spinnerActive = false
		return nil
	case errMsg:
		s.ssoAuthWaiting = false
		s.ssoAuthErr = formatAWSError(msg.err)
		m.spinnerActive = false
		return nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc":
			if m.credentialPrompt.awaitingSsoAuth {
				return m.cancelCredentialPromptSsoAuthorization("SSO authorization cancelled")
			}
			s.mode = contextTableModeTable
			s.ssoRegistrationID = ""
			s.ssoRegistration = nil
			s.ssoAuthURI = ""
			s.ssoAuthWaiting = false
			s.ssoAuthErr = ""
			m.spinnerActive = false
			_ = s.open(m, contextTableCredentials)
			m.status = "SSO registration closed"
			return nil
		case "r":
			return s.registerSSORegistration(m)
		case "a":
			return s.authorizeSSORegistration(m)
		}
	}
	return nil
}

func (s *contextTableScreen) registerSSORegistration(m *model) tea.Cmd {
	if !m.credentialEncryptionReady() {
		return m.encryptionPrompt.open(m, credentialEncryptionRegisterSSO)
	}
	client := s.ensureSSORegistrationClient(m)
	if client == nil {
		return nil
	}
	s.ssoAuthErr = ""
	m.status = "registering SSO registration " + credentialAlias(m, s.ssoRegistrationID)
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, registerSSOClientCmd(client))
}

func (s *contextTableScreen) registerAndAuthorizeSSORegistration(m *model) tea.Cmd {
	if !m.credentialEncryptionReady() {
		return m.encryptionPrompt.open(m, credentialEncryptionRegisterAndAuthorizeSSO)
	}
	client := s.ensureSSORegistrationClient(m)
	if client == nil {
		return nil
	}
	s.ssoAuthErr = ""
	s.ssoAuthURI = ""
	s.ssoAuthWaiting = false
	m.status = "starting SSO authorization for " + credentialAlias(m, s.ssoRegistrationID)
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, registerAndStartDeviceAuthCmd(client))
}

func (s *contextTableScreen) authorizeSSORegistration(m *model) tea.Cmd {
	if !m.credentialEncryptionReady() {
		return m.encryptionPrompt.open(m, credentialEncryptionAuthorizeSSO)
	}
	client := s.ensureSSORegistrationClient(m)
	if client == nil {
		return nil
	}
	if !client.clientRegistrationValidAt(time.Now()) {
		s.ssoAuthErr = "register this SSO registration before authorizing it"
		m.status = "⚠ register this SSO registration before authorizing it"
		return nil
	}
	s.ssoAuthErr = ""
	s.ssoAuthURI = ""
	s.ssoAuthWaiting = false
	m.status = "starting SSO authorization for " + credentialAlias(m, s.ssoRegistrationID)
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, authorizeSSOClientCmd(client))
}

func (s *contextTableScreen) ensureSSORegistrationClient(m *model) *ssoClient {
	if s.ssoRegistration != nil {
		return s.ssoRegistration
	}
	credential, ok := m.contextIndex.Credentials[s.ssoRegistrationID]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		m.status = "⚠ unknown SSO registration credential: " + string(s.ssoRegistrationID)
		return nil
	}
	s.ssoRegistration = newSSORegistrationClient(*credential.SSORegistration, m.creds.SSORegistrations[s.ssoRegistrationID])
	return s.ssoRegistration
}

func (c *ssoClient) clientRegistrationValidAt(now time.Time) bool {
	if c == nil {
		return false
	}
	return c.clientID != "" &&
		c.clientSecret != "" &&
		!c.registrationExpires.IsZero() &&
		now.Before(c.registrationExpires)
}

func (m *model) persistSSORegistrationClient(id config.CredentialID, msg ssoRegistrationRegisteredMsg) error {
	return m.persistSSORegistrationClientMaterial(id, msg.clientID, msg.clientSecret, msg.registrationExpires)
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
		sso.AccessToken = msg.accessToken
		sso.RefreshToken = msg.refreshToken
		sso.TokenExpires = msg.tokenExpires
		c.SSORegistrations[id] = sso
	})
}

func (s *contextTableScreen) ssoRegistrationModalView(m *model) string {
	id := s.ssoRegistrationID
	credential, ok := m.contextIndex.Credentials[id]
	if !ok || credential.SSORegistration == nil {
		return errStyle.Render("⚠ unknown SSO registration credential")
	}
	creds := m.creds.SSORegistrations[id]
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
	if s.ssoAuthErr != "" {
		lines = append(lines, "", errStyle.Render("⚠ "+s.ssoAuthErr))
	}
	if s.ssoAuthURI != "" {
		waiting := dimStyle.Render("waiting for authorization...")
		if s.ssoAuthWaiting {
			waiting = dimStyle.Render(m.spinner.View() + " waiting for authorization...")
		}
		lines = append(lines, "", dimStyle.Render("Authorization URL"), s.ssoAuthURI, "", waiting)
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

package contexts

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// OpenSSORegistrationModal shows the registration/authorization modal for an
// SSO registration credential.
func (c *Component) OpenSSORegistrationModal(h Host, id config.CredentialID) tea.Cmd {
	s := &c.Table
	_ = s
	credential, ok := c.Index.Credentials[id]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		h.SetStatus("⚠ unknown SSO registration credential: " + string(id))
		return nil
	}
	s.Mode = TableModeSSORegistrationModal
	s.SSORegistrationID = id
	s.SSORegistration = NewSSORegistrationClient(*credential.SSORegistration, c.Creds.SSORegistrations[id])
	s.SSOAuthURI = ""
	s.SSOAuthParams = DeviceAuthParams{}
	s.SSOAuthWaiting = false
	s.SSOAuthErr = ""
	h.SetStatus("")
	return nil
}

func (c *Component) updateSSORegistrationModal(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	switch msg := msg.(type) {
	case SSORegistrationRegisteredMsg:
		return c.handleSSORegistrationRegistered(h, msg)
	case DeviceAuthStartedMsg:
		return c.handleDeviceAuthStarted(h, msg)
	case AuthPollMsg:
		if s.SSOAuthWaiting && s.SSORegistration != nil {
			return PollTokenCmd(s.SSOAuthParams, s.SSORegistration)
		}
		return nil
	case AuthCompleteMsg:
		return c.handleSSOAuthComplete(h, msg)
	case AuthTimeoutMsg:
		s.SSOAuthWaiting = false
		s.SSOAuthErr = "device authorization expired; try again"
		_ = h.SetBusy(false)
		return nil
	case ErrMsg:
		s.SSOAuthWaiting = false
		s.SSOAuthErr = awserror.Format(msg.Err)
		_ = h.SetBusy(false)
		return nil
	case tea.KeyPressMsg:
		return c.handleSSORegistrationModalKey(h, msg)
	}
	return nil
}

// handleSSORegistrationRegistered records and persists the (re)registered
// OIDC client.
func (c *Component) handleSSORegistrationRegistered(h Host, msg SSORegistrationRegisteredMsg) tea.Cmd {
	s := &c.Table
	if s.SSORegistration == nil || s.SSORegistrationID == "" {
		return nil
	}
	s.SSORegistration.SetRegistration(msg.ClientID, msg.ClientSecret, msg.RegistrationExpires)
	if err := c.persistSSORegistrationClient(h, s.SSORegistrationID, msg); err != nil {
		s.SSOAuthErr = err.Error()
		h.SetStatus("⚠ " + err.Error())
		return nil
	}
	c.SyncResolverCreds()
	s.SSOAuthErr = ""
	_ = h.SetBusy(false)
	h.SetStatus("registered SSO registration " + c.CredentialAlias(s.SSORegistrationID))
	return nil
}

// handleDeviceAuthStarted persists the registration material that device auth
// minted, surfaces the verification URI, and arms token polling. A persist
// failure tears the modal's auth state back down.
func (c *Component) handleDeviceAuthStarted(h Host, msg DeviceAuthStartedMsg) tea.Cmd {
	s := &c.Table
	if s.SSORegistration == nil || s.SSORegistrationID == "" {
		return nil
	}
	s.SSORegistration.SetRegistration(msg.ClientID, msg.ClientSecret, msg.RegistrationExpires)
	if err := c.persistSSORegistrationClientMaterial(h, s.SSORegistrationID, msg.ClientID, msg.ClientSecret, msg.RegistrationExpires); err != nil {
		s.SSORegistration = nil
		s.SSOAuthURI = ""
		s.SSOAuthParams = DeviceAuthParams{}
		s.SSOAuthWaiting = false
		s.SSOAuthErr = err.Error()
		_ = h.SetBusy(false)
		h.SetStatus("⚠ " + err.Error())
		return nil
	}
	c.SyncResolverCreds()
	s.SSOAuthURI = msg.VerificationURIComplete
	s.SSOAuthParams = DeviceAuthParams{
		Region:       s.SSORegistration.Region(),
		ClientID:     msg.ClientID,
		ClientSecret: msg.ClientSecret,
		DeviceCode:   msg.DeviceCode,
		Interval:     time.Duration(max(msg.Interval, 1)) * time.Second,
		Deadline:     DeviceDeadline(msg.ExpiresIn),
	}
	s.SSOAuthWaiting = true
	s.SSOAuthErr = ""
	_ = h.SetBusy(true)
	return PollTokenCmd(s.SSOAuthParams, s.SSORegistration)
}

// handleSSOAuthComplete records and persists the authorized token, then
// resolves the credential prompt's pending authorization when one is waiting.
func (c *Component) handleSSOAuthComplete(h Host, msg AuthCompleteMsg) tea.Cmd {
	s := &c.Table
	if s.SSORegistration == nil || s.SSORegistrationID == "" {
		return nil
	}
	s.SSORegistration.SetToken(msg.AccessToken, msg.RefreshToken, msg.TokenExpires)
	if err := c.persistSSORegistrationToken(h, s.SSORegistrationID, msg); err != nil {
		s.SSOAuthErr = err.Error()
		h.SetStatus("⚠ " + err.Error())
		return nil
	}
	c.SyncResolverCreds()
	s.SSOAuthWaiting = false
	s.SSOAuthURI = ""
	s.SSOAuthParams = DeviceAuthParams{}
	s.SSOAuthErr = ""
	_ = h.SetBusy(false)
	if c.CredPrompt.AwaitingSsoAuth {
		return c.completeCredPromptSsoAuthorization(h, "authorized SSO registration "+c.CredentialAlias(s.SSORegistrationID))
	}
	h.SetStatus("authorized SSO registration " + c.CredentialAlias(s.SSORegistrationID))
	return nil
}

// handleSSORegistrationModalKey handles the modal's esc/register/authorize
// keys; all other keys are swallowed (the modal owns the screen).
func (c *Component) handleSSORegistrationModalKey(h Host, msg tea.KeyPressMsg) tea.Cmd {
	s := &c.Table
	switch msg.String() {
	case "esc":
		if c.CredPrompt.AwaitingSsoAuth {
			return c.cancelCredPromptSsoAuthorization(h, "SSO authorization cancelled")
		}
		s.Mode = TableModeTable
		s.SSORegistrationID = ""
		s.SSORegistration = nil
		s.SSOAuthURI = ""
		s.SSOAuthWaiting = false
		s.SSOAuthErr = ""
		_ = h.SetBusy(false)
		_ = c.open(h, TableCredentials)
		h.SetStatus("SSO registration closed")
		return nil
	case "r":
		return c.RegisterSSORegistration(h)
	case "a":
		return c.AuthorizeSSORegistration(h)
	}
	return nil
}

// RegisterSSORegistration (re)registers the OIDC client (encryption-gated).
func (c *Component) RegisterSSORegistration(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if !h.CredentialEncryptionReady() {
		return c.openEncryptionPrompt(h, EncryptionRegisterSSO)
	}
	client := c.ensureSSORegistrationClient(h)
	if client == nil {
		return nil
	}
	s.SSOAuthErr = ""
	h.SetStatus("registering SSO registration " + c.CredentialAlias(s.SSORegistrationID))
	_ = h.SetBusy(true)
	return tea.Batch(h.SetBusy(true), RegisterSSOClientCmd(client))
}

// RegisterAndAuthorizeSSORegistration chains registration into device auth.
func (c *Component) RegisterAndAuthorizeSSORegistration(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if !h.CredentialEncryptionReady() {
		return c.openEncryptionPrompt(h, EncryptionRegisterAndAuthorizeSSO)
	}
	client := c.ensureSSORegistrationClient(h)
	if client == nil {
		return nil
	}
	s.SSOAuthErr = ""
	s.SSOAuthURI = ""
	s.SSOAuthWaiting = false
	h.SetStatus("starting SSO authorization for " + c.CredentialAlias(s.SSORegistrationID))
	_ = h.SetBusy(true)
	return tea.Batch(h.SetBusy(true), RegisterAndStartDeviceAuthCmd(client))
}

// AuthorizeSSORegistration starts device authorization (encryption-gated).
func (c *Component) AuthorizeSSORegistration(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	if !h.CredentialEncryptionReady() {
		return c.openEncryptionPrompt(h, EncryptionAuthorizeSSO)
	}
	client := c.ensureSSORegistrationClient(h)
	if client == nil {
		return nil
	}
	if !client.ClientRegistrationValidAt(time.Now()) {
		s.SSOAuthErr = "register this SSO registration before authorizing it"
		h.SetStatus("⚠ register this SSO registration before authorizing it")
		return nil
	}
	s.SSOAuthErr = ""
	s.SSOAuthURI = ""
	s.SSOAuthWaiting = false
	h.SetStatus("starting SSO authorization for " + c.CredentialAlias(s.SSORegistrationID))
	_ = h.SetBusy(true)
	return tea.Batch(h.SetBusy(true), AuthorizeSSOClientCmd(client))
}

func (c *Component) ensureSSORegistrationClient(h Host) *SSOClient {
	s := &c.Table
	_ = s
	if s.SSORegistration != nil {
		return s.SSORegistration
	}
	credential, ok := c.Index.Credentials[s.SSORegistrationID]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		h.SetStatus("⚠ unknown SSO registration credential: " + string(s.SSORegistrationID))
		return nil
	}
	s.SSORegistration = NewSSORegistrationClient(*credential.SSORegistration, c.Creds.SSORegistrations[s.SSORegistrationID])
	return s.SSORegistration
}

func (c *Component) persistSSORegistrationClient(h Host, id config.CredentialID, msg SSORegistrationRegisteredMsg) error {
	return c.persistSSORegistrationClientMaterial(h, id, msg.ClientID, msg.ClientSecret, msg.RegistrationExpires)
}

func (c *Component) persistSSORegistrationClientMaterial(h Host, id config.CredentialID, clientID, clientSecret string, registrationExpires time.Time) error {
	return c.UpdateCreds(h, func(c *config.Creds) {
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

func (c *Component) persistSSORegistrationToken(h Host, id config.CredentialID, msg AuthCompleteMsg) error {
	return c.UpdateCreds(h, func(c *config.Creds) {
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

func (c *Component) ssoRegistrationModalView(h Host) string {
	s := &c.Table
	_ = s
	id := s.SSORegistrationID
	credential, ok := c.Index.Credentials[id]
	if !ok || credential.SSORegistration == nil {
		return c.Session.Styles.Err.Render("⚠ unknown SSO registration credential")
	}
	creds := c.Creds.SSORegistrations[id]
	clientID := firstNonEmpty(creds.ClientID, "unregistered")
	lines := []string{
		c.Session.Styles.Accent.Render("SSO Registration"),
		"",
		c.Session.Styles.Dim.Render("Alias"),
		c.CredentialAlias(id),
		"",
		c.Session.Styles.Dim.Render("Credential ID"),
		string(id),
		"",
		c.Session.Styles.Dim.Render("Start URL"),
		credential.SSORegistration.StartURL,
		"",
		c.Session.Styles.Dim.Render("Region"),
		credential.SSORegistration.Region,
		"",
		c.Session.Styles.Dim.Render("Client ID"),
		clientID,
		"",
		c.Session.Styles.Dim.Render("Registration"),
		credentialExpiryStatus(creds.ClientRegistrationValid(), creds.RegistrationExpires),
		"",
		c.Session.Styles.Dim.Render("Authorization"),
		credentialExpiryStatus(creds.TokenValid(), creds.TokenExpires),
	}
	if s.SSOAuthErr != "" {
		lines = append(lines, "", c.Session.Styles.Err.Render("⚠ "+s.SSOAuthErr))
	}
	if s.SSOAuthURI != "" {
		waiting := c.Session.Styles.Dim.Render("waiting for authorization...")
		if s.SSOAuthWaiting {
			waiting = c.Session.Styles.Dim.Render(h.SpinnerView() + " waiting for authorization...")
		}
		lines = append(lines, "", c.Session.Styles.Dim.Render("Authorization URL"), s.SSOAuthURI, "", waiting)
	}
	lines = append(lines, "", c.Session.Styles.Dim.Render("r register/reregister | a authorize | esc close"))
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

// PersistSsoCreds stores a complete SSO credential set (the role flow's
// cache-refresh path) and resyncs the resolver.
func (c *Component) PersistSsoCreds(h Host, id config.CredentialID, creds config.SSOCreds) {
	if id == "" || creds.AccessToken == "" {
		return
	}
	if err := c.UpdateCreds(h, func(cr *config.Creds) {
		if cr.SSORegistrations == nil {
			cr.SSORegistrations = make(map[config.CredentialID]config.SSOCreds)
		}
		cr.SSORegistrations[id] = creds
	}); err != nil {
		h.SetStatus("⚠ " + err.Error())
		return
	}
	c.SyncResolverCreds()
}

// PersistRefreshedSSOTokens writes back token material the resolver's cached
// SSO clients refreshed in flight (see CredentialResolver.RefreshedSSOCreds
// for why the refresh itself cannot persist). It runs on the Update
// goroutine — the shell calls it for every message, so the result message of
// whatever command triggered the refresh sweeps the rotated token to disk.
// Deliberately no SyncResolverCreds: the resolver's clients are the source
// of this material, and resetting them would discard cached role credentials
// for nothing. On save failure UpdateCreds rolls back, so the drift stays
// visible and the next message retries.
func (c *Component) PersistRefreshedSSOTokens(h Host) {
	if c.Runtime == nil {
		return
	}
	resolver, ok := c.Runtime.Resolver().(*CredentialResolver)
	if !ok {
		return
	}
	refreshed := resolver.RefreshedSSOCreds(c.Creds)
	if len(refreshed) == 0 {
		return
	}
	if err := c.UpdateCreds(h, func(cr *config.Creds) {
		if cr.SSORegistrations == nil {
			cr.SSORegistrations = make(map[config.CredentialID]config.SSOCreds, len(refreshed))
		}
		for id, creds := range refreshed {
			cr.SSORegistrations[id] = creds
		}
	}); err != nil {
		h.SetStatus("⚠ " + err.Error())
	}
}

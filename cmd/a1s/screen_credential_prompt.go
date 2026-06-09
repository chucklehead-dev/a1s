package main

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

const credentialPromptMFAField = "mfa.token_code"

type credentialChallengeRetryKind int

const (
	credentialRetryNone credentialChallengeRetryKind = iota
	credentialRetryActivateTarget
	credentialRetryActivateTargetForTypeSelection
	credentialRetryResourceRegions
)

type credentialChallengeRetry struct {
	kind         credentialChallengeRetryKind
	target       config.ScopeRef
	typeName     string
	persist      bool
	credentialID config.CredentialID
}

type credentialPromptScreen struct {
	challenge       credentialChallengeError
	retry           credentialChallengeRetry
	form            form.Model
	returnState     screen
	returnOverlay   overlayKind
	awaitingSsoAuth bool
	width           int
}

func newCredentialPromptScreen() credentialPromptScreen {
	return credentialPromptScreen{
		form: form.New([]form.FieldSpec{{Name: credentialPromptMFAField, Placeholder: "mfa-code"}}),
	}
}

func (s *credentialPromptScreen) open(m *model, challenge credentialChallengeError, retry credentialChallengeRetry) tea.Cmd {
	s.challenge = challenge
	s.retry = retry
	s.returnState = m.state
	s.returnOverlay = m.overlay
	s.awaitingSsoAuth = false
	s.form.SetValue(credentialPromptMFAField, "")
	m.overlay = overlayCredentialPrompt
	m.status = ""
	m.spinnerActive = false
	m.propagateSize()
	if challenge.Kind == credentialChallengeMFA {
		return s.form.Focus(credentialPromptMFAField)
	}
	s.form.Blur()
	return nil
}

func (s *credentialPromptScreen) setSize(w, h int) {
	s.width = w
	inputW := w - 4
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

func (s *credentialPromptScreen) textEntryFocused() bool {
	return s.challenge.Kind == credentialChallengeMFA && s.form.Focused(credentialPromptMFAField)
}

func (s *credentialPromptScreen) update(m *model, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		if s.challenge.Kind == credentialChallengeMFA {
			return s.form.Update(msg)
		}
		return nil
	}
	switch km.String() {
	case "enter":
		if s.challenge.Kind == credentialChallengeExpiredSSO || s.challenge.Kind == credentialChallengeRefresh {
			return m.startCredentialSsoAuthorization()
		}
		return m.submitCredentialPromptResponse(strings.TrimSpace(s.form.Value(credentialPromptMFAField)))
	case "esc":
		return m.cancelCredentialPrompt("credential challenge cancelled")
	}
	if s.challenge.Kind == credentialChallengeMFA {
		return s.form.Update(msg)
	}
	return nil
}

func (s *credentialPromptScreen) view(m *model) string {
	switch s.challenge.Kind {
	case credentialChallengeMFA:
		return lipgloss.JoinVertical(lipgloss.Left,
			accentStyle.Render("MFA Required"),
			"",
			dimStyle.Render("Credential: ")+credentialAlias(m, s.challenge.CredentialID),
			"",
			dimStyle.Render("Token Code"),
			s.form.InputView(credentialPromptMFAField),
			"",
			dimStyle.Render("enter continue | esc cancel"),
		)
	case credentialChallengeExpiredSSO, credentialChallengeRefresh:
		return lipgloss.JoinVertical(lipgloss.Left,
			accentStyle.Render("SSO Authorization Required"),
			"",
			dimStyle.Render("Credential: ")+credentialAlias(m, s.challenge.CredentialID),
			dimStyle.Render("SSO:        ")+credentialAlias(m, s.challenge.SSORegistrationCredentialID),
			"",
			"Authorize the SSO registration before continuing.",
			"",
			dimStyle.Render("enter authorize | esc cancel"),
		)
	default:
		return dimStyle.Render("credential challenge unavailable")
	}
}

func (s *credentialPromptScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.keys.Select, m.keys.Back}
}

func (m *model) openCredentialChallengePrompt(err error, retry credentialChallengeRetry) bool {
	challenge, ok := isCredentialChallenge(err)
	if !ok {
		return false
	}
	_ = m.credentialPrompt.open(m, challenge, retry)
	return true
}

func (m *model) submitCredentialPromptResponse(response string) tea.Cmd {
	if m.contextRuntime == nil {
		m.status = "⚠ credential resolver is not configured"
		return nil
	}
	resolver, ok := m.contextRuntime.resolver.(*contextCredentialResolver)
	if !ok || resolver == nil {
		m.status = "⚠ credential resolver cannot accept challenge responses"
		return nil
	}
	if err := resolver.submitCredentialChallenge(m.credentialPrompt.challenge, response); err != nil {
		m.status = "⚠ " + err.Error()
		return nil
	}
	retry := m.restoreAfterCredentialPrompt("")
	return m.retryCredentialChallenge(retry)
}

func (m *model) startCredentialSsoAuthorization() tea.Cmd {
	challenge := m.credentialPrompt.challenge
	id := challenge.SSORegistrationCredentialID
	credential, ok := m.contextIndex.Credentials[id]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		m.status = "⚠ unknown SSO registration credential: " + string(id)
		return nil
	}
	m.credentialPrompt.awaitingSsoAuth = true
	m.overlay = overlayContextTable
	m.status = ""
	m.propagateSize()
	_ = m.contextTable.open(m, contextTableCredentials)
	_ = m.contextTable.openSSORegistrationModal(m, id)
	return m.contextTable.authorizeSSORegistration(m)
}

func (m *model) completeCredentialPromptSsoAuthorization(status string) tea.Cmd {
	retry := m.restoreAfterCredentialPrompt(status)
	m.deviceAuthSso = nil
	m.deviceAuthSSORegistrationID = ""
	m.deviceAuthReturnState = 0
	return m.retryCredentialChallenge(retry)
}

func (m *model) cancelCredentialPromptSsoAuthorization(status string) tea.Cmd {
	_ = m.restoreAfterCredentialPrompt(status)
	m.deviceAuthSso = nil
	m.deviceAuthSSORegistrationID = ""
	m.deviceAuthReturnState = 0
	return nil
}

func (m *model) cancelCredentialPrompt(status string) tea.Cmd {
	_ = m.restoreAfterCredentialPrompt(status)
	return nil
}

func (m *model) restoreAfterCredentialPrompt(status string) credentialChallengeRetry {
	retry := m.credentialPrompt.retry
	returnState := m.credentialPrompt.returnState
	returnOverlay := m.credentialPrompt.returnOverlay
	m.credentialPrompt = newCredentialPromptScreen()
	m.state = returnState
	m.overlay = returnOverlay
	m.spinnerActive = false
	m.status = status
	m.propagateSize()
	return retry
}

func (m *model) retryCredentialChallenge(retry credentialChallengeRetry) tea.Cmd {
	switch retry.kind {
	case credentialRetryActivateTarget:
		cmd, ok := m.activateTarget(retry.target, retry.typeName, retry.persist)
		if !ok && m.status == "" && !m.credentialPromptOpen() {
			m.status = "⚠ could not resume credential challenge"
		}
		return cmd
	case credentialRetryActivateTargetForTypeSelection:
		cmd, ok := m.activateTargetForTypeSelection(retry.target)
		if !ok && m.status == "" && !m.credentialPromptOpen() {
			m.status = "⚠ could not resume credential challenge"
		}
		return cmd
	case credentialRetryResourceRegions:
		return m.contextTable.openResourceRegionPicker(m, []config.CredentialID{retry.credentialID})
	default:
		return nil
	}
}

func (m *model) credentialPromptOpen() bool {
	return m.overlay == overlayCredentialPrompt
}

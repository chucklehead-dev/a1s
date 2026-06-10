package contexts

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

const CredentialPromptMFAField = "mfa.token_code"

type ChallengeRetryKind int

const (
	RetryNone ChallengeRetryKind = iota
	RetryActivateTarget
	RetryActivateTargetForTypeSelection
	RetryResourceRegions
)

type ChallengeRetry struct {
	Kind         ChallengeRetryKind
	Target       config.ScopeRef
	TypeName     string
	Persist      bool
	CredentialID config.CredentialID
}

type CredentialPromptScreen struct {
	Challenge       ChallengeError
	Retry           ChallengeRetry
	form            form.Model
	returnSurface   SurfaceToken
	AwaitingSsoAuth bool
	width           int
}

func NewCredentialPromptScreen() CredentialPromptScreen {
	return CredentialPromptScreen{
		form: form.New([]form.FieldSpec{{Name: CredentialPromptMFAField, Placeholder: "mfa-code"}}),
	}
}

func (c *Component) openCredPrompt(h Host, challenge ChallengeError, retry ChallengeRetry) tea.Cmd {
	s := &c.CredPrompt
	s.Challenge = challenge
	s.Retry = retry
	s.AwaitingSsoAuth = false
	s.form.SetValue(CredentialPromptMFAField, "")
	s.returnSurface = h.OpenSurface(OverlayCredentialPrompt)
	h.SetStatus("")
	_ = h.SetBusy(false)
	if challenge.Kind == ChallengeMFA {
		return s.form.Focus(CredentialPromptMFAField)
	}
	s.form.Blur()
	return nil
}

func (s *CredentialPromptScreen) SetSize(w, h int) {
	s.width = w
	inputW := w - 4
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

// CredentialPromptTextEntryFocused reports whether the MFA field captures
// text input (the registry's text-entry gate).
func (c *Component) CredentialPromptTextEntryFocused() bool {
	s := &c.CredPrompt
	return s.Challenge.Kind == ChallengeMFA && s.form.Focused(CredentialPromptMFAField)
}

// UpdateCredentialPrompt drives the MFA / expired-SSO challenge modal.
func (c *Component) UpdateCredentialPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.CredPrompt
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		if s.Challenge.Kind == ChallengeMFA {
			return s.form.Update(msg)
		}
		return nil
	}
	switch km.String() {
	case "enter":
		if s.Challenge.Kind == ChallengeExpiredSSO || s.Challenge.Kind == ChallengeRefresh {
			return c.startCredentialSsoAuthorization(h)
		}
		return c.submitCredentialPromptResponse(h, strings.TrimSpace(s.form.Value(CredentialPromptMFAField)))
	case "esc":
		return c.cancelCredentialPrompt(h, "credential challenge cancelled")
	}
	if s.Challenge.Kind == ChallengeMFA {
		return s.form.Update(msg)
	}
	return nil
}

// CredentialPromptView renders the challenge modal.
func (c *Component) CredentialPromptView(h Host) string {
	s := &c.CredPrompt
	switch s.Challenge.Kind {
	case ChallengeMFA:
		return lipgloss.JoinVertical(lipgloss.Left,
			c.Session.Styles.Accent.Render("MFA Required"),
			"",
			c.Session.Styles.Dim.Render("Credential: ")+c.CredentialAlias(s.Challenge.CredentialID),
			"",
			c.Session.Styles.Dim.Render("Token Code"),
			s.form.InputView(CredentialPromptMFAField),
			"",
			c.Session.Styles.Dim.Render("enter continue | esc cancel"),
		)
	case ChallengeExpiredSSO, ChallengeRefresh:
		return lipgloss.JoinVertical(lipgloss.Left,
			c.Session.Styles.Accent.Render("SSO Authorization Required"),
			"",
			c.Session.Styles.Dim.Render("Credential: ")+c.CredentialAlias(s.Challenge.CredentialID),
			c.Session.Styles.Dim.Render("SSO:        ")+c.CredentialAlias(s.Challenge.SSORegistrationCredentialID),
			"",
			"Authorize the SSO registration before continuing.",
			"",
			c.Session.Styles.Dim.Render("enter authorize | esc cancel"),
		)
	default:
		return c.Session.Styles.Dim.Render("credential challenge unavailable")
	}
}

// CredentialPromptHelpBindings is the modal's footer help.
func (c *Component) CredentialPromptHelpBindings(_ Host) []key.Binding {
	return []key.Binding{c.Session.Keys.Select, c.Session.Keys.Back}
}

// OpenCredentialChallenge opens the challenge prompt when err is one,
// reporting whether it did (the activation ladder's gate).
func (c *Component) OpenCredentialChallenge(h Host, err error, retry ChallengeRetry) bool {
	challenge, ok := IsChallenge(err)
	if !ok {
		return false
	}
	_ = c.openCredPrompt(h, challenge, retry)
	return true
}

func (c *Component) submitCredentialPromptResponse(h Host, response string) tea.Cmd {
	if c.Runtime == nil {
		h.SetStatus("⚠ credential resolver is not configured")
		return nil
	}
	resolver, ok := c.Runtime.Resolver().(*CredentialResolver)
	if !ok || resolver == nil {
		h.SetStatus("⚠ credential resolver cannot accept challenge responses")
		return nil
	}
	if err := resolver.SubmitChallenge(c.CredPrompt.Challenge, response); err != nil {
		h.SetStatus("⚠ " + err.Error())
		return nil
	}
	retry := c.restoreAfterCredentialPrompt(h, "")
	return c.RetryCredentialChallenge(h, retry)
}

func (c *Component) startCredentialSsoAuthorization(h Host) tea.Cmd {
	challenge := c.CredPrompt.Challenge
	id := challenge.SSORegistrationCredentialID
	credential, ok := c.Index.Credentials[id]
	if !ok || credential.Provider != config.CredentialProviderSSORegistration || credential.SSORegistration == nil {
		h.SetStatus("⚠ unknown SSO registration credential: " + string(id))
		return nil
	}
	c.CredPrompt.AwaitingSsoAuth = true
	_ = h.OpenSurface(OverlayContextTable)
	h.SetStatus("")
	_ = c.open(h, TableCredentials)
	_ = c.OpenSSORegistrationModal(h, id)
	return c.AuthorizeSSORegistration(h)
}

func (c *Component) completeCredPromptSsoAuthorization(h Host, status string) tea.Cmd {
	retry := c.restoreAfterCredentialPrompt(h, status)
	return c.RetryCredentialChallenge(h, retry)
}

func (c *Component) cancelCredPromptSsoAuthorization(h Host, status string) tea.Cmd {
	_ = c.restoreAfterCredentialPrompt(h, status)
	return nil
}

func (c *Component) cancelCredentialPrompt(h Host, status string) tea.Cmd {
	_ = c.restoreAfterCredentialPrompt(h, status)
	return nil
}

func (c *Component) restoreAfterCredentialPrompt(h Host, status string) ChallengeRetry {
	retry := c.CredPrompt.Retry
	token := c.CredPrompt.returnSurface
	c.CredPrompt = NewCredentialPromptScreen()
	h.RestoreSurface(token)
	_ = h.SetBusy(false)
	h.SetStatus(status)
	return retry
}

// RetryCredentialChallenge re-runs the action a challenge interrupted.
func (c *Component) RetryCredentialChallenge(h Host, retry ChallengeRetry) tea.Cmd {
	switch retry.Kind {
	case RetryActivateTarget:
		return h.ActivateTarget(retry.Target, retry.TypeName, retry.Persist, "⚠ could not resume credential challenge")
	case RetryActivateTargetForTypeSelection:
		return h.ActivateTarget(retry.Target, "", false, "⚠ could not resume credential challenge")
	case RetryResourceRegions:
		return c.OpenResourceRegionPicker(h, []config.CredentialID{retry.CredentialID})
	default:
		return nil
	}
}

package main

import (
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

const (
	credentialEncryptionPassphraseField = "credential_encryption.passphrase"
	credentialEncryptionConfirmField    = "credential_encryption.confirm"
)

type credentialEncryptionAction int

const (
	credentialEncryptionNoAction credentialEncryptionAction = iota
	credentialEncryptionRegisterSSO
	credentialEncryptionAuthorizeSSO
	credentialEncryptionRegisterAndAuthorizeSSO
)

func (a credentialEncryptionAction) run(m *model) tea.Cmd {
	switch a {
	case credentialEncryptionRegisterSSO:
		return m.contextTable.registerSSORegistration(m)
	case credentialEncryptionAuthorizeSSO:
		return m.contextTable.authorizeSSORegistration(m)
	case credentialEncryptionRegisterAndAuthorizeSSO:
		return m.contextTable.registerAndAuthorizeSSORegistration(m)
	default:
		return nil
	}
}

type credentialEncryptionScreen struct {
	form          form.Model
	action        credentialEncryptionAction
	returnState   screen
	returnOverlay overlayKind
	err           string
	w, h          int
}

func newCredentialEncryptionScreen() credentialEncryptionScreen {
	return credentialEncryptionScreen{
		form: form.New([]form.FieldSpec{
			{Name: credentialEncryptionPassphraseField, Placeholder: "passphrase", Password: true},
			{Name: credentialEncryptionConfirmField, Placeholder: "confirm-passphrase", Password: true},
		}),
	}
}

func (s *credentialEncryptionScreen) open(m *model, action credentialEncryptionAction) tea.Cmd {
	s.action = action
	s.returnState = m.state
	s.returnOverlay = m.overlay
	s.err = ""
	s.form.SetValue(credentialEncryptionPassphraseField, "")
	s.form.SetValue(credentialEncryptionConfirmField, "")
	m.overlay = overlayCredentialEncryption
	m.status = ""
	m.spinnerActive = false
	m.propagateSize()
	return s.form.Focus(credentialEncryptionPassphraseField)
}

func (s *credentialEncryptionScreen) setSize(w, h int) {
	s.w, s.h = w, h
	inputW := modalContentWidth(w) - 2
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

func (s *credentialEncryptionScreen) textEntryFocused() bool {
	return s.form.AnyFocused()
}

func (s *credentialEncryptionScreen) update(m *model, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return s.form.Update(msg)
	}
	switch km.String() {
	case "tab":
		return s.form.FocusNext(1)
	case "shift+tab":
		return s.form.FocusNext(-1)
	case "enter":
		return s.submit(m)
	case "esc":
		s.close(m, "credential encryption cancelled")
		return nil
	default:
		return s.form.Update(msg)
	}
}

func (s *credentialEncryptionScreen) submit(m *model) tea.Cmd {
	passphrase := s.form.Value(credentialEncryptionPassphraseField)
	confirm := s.form.Value(credentialEncryptionConfirmField)
	switch {
	case passphrase == "":
		s.err = "passphrase is required"
		return nil
	case passphrase != confirm:
		s.err = "passphrases do not match"
		return nil
	case m.store == nil || m.store.Creds == nil:
		s.close(m, "")
		return s.action.run(m)
	default:
		if err := m.store.Creds.SetPassphrase(passphrase); err != nil {
			s.err = err.Error()
			return nil
		}
		action := s.action
		s.close(m, "")
		return action.run(m)
	}
}

func (s *credentialEncryptionScreen) close(m *model, status string) {
	s.action = credentialEncryptionNoAction
	s.form.SetValue(credentialEncryptionPassphraseField, "")
	s.form.SetValue(credentialEncryptionConfirmField, "")
	s.form.Blur()
	m.state = s.returnState
	m.overlay = s.returnOverlay
	m.status = status
	m.propagateSize()
}

func (s *credentialEncryptionScreen) view(m *model) string {
	lines := []string{
		accentStyle.Render("Encrypt Credentials"),
		"",
		dimStyle.Render("Choose a passphrase to encrypt sensitive credential material."),
		dimStyle.Render("This includes SSO client secrets and refresh tokens."),
		"",
		dimStyle.Render("Passphrase"),
		s.form.InputView(credentialEncryptionPassphraseField),
		"",
		dimStyle.Render("Confirm Passphrase"),
		s.form.InputView(credentialEncryptionConfirmField),
	}
	if strings.TrimSpace(s.err) != "" {
		lines = append(lines, "", errStyle.Render("⚠ "+s.err))
	}
	lines = append(lines, "", dimStyle.Render("enter save | tab switch | esc cancel"))
	return framedModal(lipgloss.JoinVertical(lipgloss.Left, lines...), s.w, s.h)
}

func (s *credentialEncryptionScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Select, appkeys.FieldSwitch, m.browse.Session.Keys.Back}
}

func (m *model) credentialEncryptionReady() bool {
	return m.store == nil || m.store.Creds == nil || m.store.Creds.HasPassphrase()
}

package contexts

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
)

const (
	CredentialEncryptionPassphraseField = "credential_encryption.passphrase"
	CredentialEncryptionConfirmField    = "credential_encryption.confirm"
)

// EncryptionAction is what to resume after the passphrase is set: the
// encryption gate interposes before the SSO registration flows.
type EncryptionAction int

const (
	EncryptionNoAction EncryptionAction = iota
	EncryptionRegisterSSO
	EncryptionAuthorizeSSO
	EncryptionRegisterAndAuthorizeSSO
)

func (c *Component) runEncryptionAction(h Host, a EncryptionAction) tea.Cmd {
	switch a {
	case EncryptionRegisterSSO:
		return c.RegisterSSORegistration(h)
	case EncryptionAuthorizeSSO:
		return c.AuthorizeSSORegistration(h)
	case EncryptionRegisterAndAuthorizeSSO:
		return c.RegisterAndAuthorizeSSORegistration(h)
	default:
		return nil
	}
}

// EncryptionScreen is the first-use passphrase modal.
type EncryptionScreen struct {
	form          form.Model
	Action        EncryptionAction
	returnSurface SurfaceToken
	Err           string
	w, h          int
}

func NewEncryptionScreen() EncryptionScreen {
	return EncryptionScreen{
		form: form.New([]form.FieldSpec{
			{Name: CredentialEncryptionPassphraseField, Placeholder: "passphrase", Password: true},
			{Name: CredentialEncryptionConfirmField, Placeholder: "confirm-passphrase", Password: true},
		}),
	}
}

func (c *Component) openEncryptionPrompt(h Host, action EncryptionAction) tea.Cmd {
	s := &c.Encryption
	s.Action = action
	s.Err = ""
	s.form.SetValue(CredentialEncryptionPassphraseField, "")
	s.form.SetValue(CredentialEncryptionConfirmField, "")
	s.returnSurface = h.OpenSurface(OverlayCredentialEncryption)
	h.SetStatus("")
	_ = h.SetBusy(false)
	return s.form.Focus(CredentialEncryptionPassphraseField)
}

func (s *EncryptionScreen) SetSize(w, h int) {
	s.w, s.h = w, h
	inputW := tuimodal.ContentWidth(w) - 2
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

// TextEntryFocused reports whether the passphrase form captures text input.
func (s *EncryptionScreen) TextEntryFocused() bool {
	return s.form.AnyFocused()
}

// UpdateEncryptionPrompt drives the passphrase modal.
func (c *Component) UpdateEncryptionPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Encryption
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
		return c.SubmitEncryptionPrompt(h)
	case "esc":
		c.closeEncryptionPrompt(h, "credential encryption cancelled")
		return nil
	default:
		return s.form.Update(msg)
	}
}

// SetValue writes a form field (whole-model tests).
func (s *EncryptionScreen) SetValue(field, value string) { s.form.SetValue(field, value) }

// SubmitEncryptionPrompt validates and applies the passphrase, then resumes
// the gated action.
func (c *Component) SubmitEncryptionPrompt(h Host) tea.Cmd {
	s := &c.Encryption
	passphrase := s.form.Value(CredentialEncryptionPassphraseField)
	confirm := s.form.Value(CredentialEncryptionConfirmField)
	switch {
	case passphrase == "":
		s.Err = "passphrase is required"
		return nil
	case passphrase != confirm:
		s.Err = "passphrases do not match"
		return nil
	default:
		if err := h.SetCredentialPassphrase(passphrase); err != nil {
			s.Err = err.Error()
			return nil
		}
		action := s.Action
		c.closeEncryptionPrompt(h, "")
		return c.runEncryptionAction(h, action)
	}
}

func (c *Component) closeEncryptionPrompt(h Host, status string) {
	s := &c.Encryption
	s.Action = EncryptionNoAction
	s.form.SetValue(CredentialEncryptionPassphraseField, "")
	s.form.SetValue(CredentialEncryptionConfirmField, "")
	s.form.Blur()
	h.RestoreSurface(s.returnSurface)
	h.SetStatus(status)
}

// EncryptionPromptView renders the passphrase modal (framed).
func (c *Component) EncryptionPromptView(_ Host) string {
	s := &c.Encryption
	st := c.Session.Styles
	lines := []string{
		st.Accent.Render("Encrypt Credentials"),
		"",
		st.Dim.Render("Choose a passphrase to encrypt sensitive credential material."),
		st.Dim.Render("This includes SSO client secrets and refresh tokens."),
		"",
		st.Dim.Render("Passphrase"),
		s.form.InputView(CredentialEncryptionPassphraseField),
		"",
		st.Dim.Render("Confirm Passphrase"),
		s.form.InputView(CredentialEncryptionConfirmField),
	}
	if strings.TrimSpace(s.Err) != "" {
		lines = append(lines, "", st.Err.Render("⚠ "+s.Err))
	}
	lines = append(lines, "", st.Dim.Render("enter save | tab switch | esc cancel"))
	return tuimodal.Framed(lipgloss.JoinVertical(lipgloss.Left, lines...), s.w, s.h, st.TableBorder)
}

// EncryptionHelpBindings is the modal's footer help.
func (c *Component) EncryptionHelpBindings(_ Host) []key.Binding {
	return []key.Binding{c.Session.Keys.Select, appkeys.FieldSwitch, c.Session.Keys.Back}
}

package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// contextTableAdapter binds the contexts cluster's table (Component-dispatched
// over the Host facade) onto screenController + helpLayoutController. The
// adapter is constructed per registry lookup; it carries no state.
type contextTableAdapter struct{ m *model }

var (
	_ screenController     = contextTableAdapter{}
	_ helpLayoutController = contextTableAdapter{}
)

func (a contextTableAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.contexts.UpdateTable(m, msg)
}
func (a contextTableAdapter) view(m *model) string { return m.contexts.TableView(m) }
func (a contextTableAdapter) setSize(w, h int)     { a.m.contexts.SetTableSize(w, h) }
func (a contextTableAdapter) helpBindings(m *model) []key.Binding {
	return m.contexts.TableHelpBindings(m)
}
func (a contextTableAdapter) helpLayout(m *model) helpLayout {
	return m.contexts.TableHelpLayout(m)
}

// credentialPromptAdapter binds the contexts credential challenge modal.
type credentialPromptAdapter struct{ m *model }

var _ screenController = credentialPromptAdapter{}

func (a credentialPromptAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.contexts.UpdateCredentialPrompt(m, msg)
}
func (a credentialPromptAdapter) view(m *model) string { return m.contexts.CredentialPromptView(m) }
func (a credentialPromptAdapter) setSize(w, h int)     { a.m.contexts.CredPrompt.SetSize(w, h) }
func (a credentialPromptAdapter) helpBindings(m *model) []key.Binding {
	return m.contexts.CredentialPromptHelpBindings(m)
}

// credentialEncryptionAdapter binds the contexts passphrase modal.
type credentialEncryptionAdapter struct{ m *model }

var _ screenController = credentialEncryptionAdapter{}

func (a credentialEncryptionAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.contexts.UpdateEncryptionPrompt(m, msg)
}
func (a credentialEncryptionAdapter) view(m *model) string { return m.contexts.EncryptionPromptView(m) }
func (a credentialEncryptionAdapter) setSize(w, h int)     { a.m.contexts.Encryption.SetSize(w, h) }
func (a credentialEncryptionAdapter) helpBindings(m *model) []key.Binding {
	return m.contexts.EncryptionHelpBindings(m)
}

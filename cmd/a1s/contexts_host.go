package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// *model implements contexts.Host: the contexts cluster's facade onto the
// root model. Unlike mutate.Host it does not embed browse.Host — contexts
// precedes browsing. Seventeen methods, two over the ≤15 discipline (accepted:
// ActivateTarget and FinishScopeDelete each absorb several former model
// touches, and Status() is the accepted read; see
// internal/app/contexts/host.go). Every method is a one-line
// delegation — growth beyond that is facade leak.
var _ contexts.Host = (*model)(nil)

func (m *model) Config() *config.Config { return &m.cfg }

func (m *model) Status() string { return m.status }

func (m *model) ApplyConfigMutation(mutate func(*config.Config)) []string {
	return m.applyConfigMutation(mutate)
}

func (m *model) PersistConfig() { m.persistConfig() }

func (m *model) SaveCreds(creds config.Creds) error {
	if m.store == nil {
		return nil
	}
	return m.store.Creds.Save(creds)
}

func (m *model) CredentialEncryptionReady() bool {
	return m.store == nil || m.store.Creds == nil || m.store.Creds.HasPassphrase()
}

func (m *model) SetCredentialPassphrase(passphrase string) error {
	if m.store == nil || m.store.Creds == nil {
		return nil
	}
	return m.store.Creds.SetPassphrase(passphrase)
}

func (m *model) OpenSurface(o contexts.Overlay) contexts.SurfaceToken {
	token := contexts.NewSurfaceToken(int(m.state), int(m.overlay))
	switch o {
	case contexts.OverlayContextTable:
		// The scope table interposes as an overlay over the current screen
		// (the SSO authorization path); the screen itself is untouched.
		m.overlay = overlayContextTable
	case contexts.OverlayCredentialPrompt:
		m.overlay = overlayCredentialPrompt
	case contexts.OverlayCredentialEncryption:
		m.overlay = overlayCredentialEncryption
	default:
		m.overlay = overlayNone
	}
	m.propagateSize()
	return token
}

func (m *model) RestoreSurface(t contexts.SurfaceToken) {
	state, overlay := t.Parts()
	m.state = screen(state)
	m.overlay = overlayKind(overlay)
	m.propagateSize()
}

// ActivateTarget wires the target's credentials into awsSession and starts
// browsing. An empty typeName routes to type selection. fallbackStatus is set
// only when activation failed without opening a credential challenge or its
// own status — the cluster's three call sites carry distinct messages.
func (m *model) ActivateTarget(ref config.ScopeRef, typeName string, persist bool, fallbackStatus string) tea.Cmd {
	var cmd tea.Cmd
	var ok bool
	if strings.TrimSpace(typeName) == "" {
		cmd, ok = m.activateTargetForTypeSelection(ref)
	} else {
		cmd, ok = m.activateTarget(ref, typeName, persist)
	}
	if !ok && m.status == "" && !m.credentialPromptOpen() && fallbackStatus != "" {
		m.status = fallbackStatus
	}
	return cmd
}

func (m *model) ActiveTypeName() string { return currentResourceType(m) }

func (m *model) RegionRuntime(id config.RegionScopeID) *contexts.RegionRuntime {
	return m.resourceRuntimeByID(id)
}

// FinishScopeDelete applies the app-side fallout of a credential/scope
// delete: tear down the active context when it was removed, or re-browse a
// surviving group whose membership changed (list cache invalidated first).
func (m *model) FinishScopeDelete(removedActive, modifiedActiveGroup bool) tea.Cmd {
	if removedActive {
		m.clearActiveContextAfterDelete()
		return m.resourceType.showCommands(m)
	}
	if modifiedActiveGroup && m.activeGroupScopeID != "" && m.aws != nil && strings.TrimSpace(m.aws.typeName) != "" {
		delete(m.browse.Session.ListCache, m.listKey(m.aws.typeName))
		cmd, _ := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(m.activeGroupScopeID)}, m.aws.typeName, false)
		return cmd
	}
	return nil
}

func (m *model) credentialPromptOpen() bool {
	return m.overlay == overlayCredentialPrompt
}

// scopeActive reports whether a region or group scope is currently active —
// the gate the types table reads to decide enter routing.
func (m *model) scopeActive() bool {
	return m.activeTarget.Complete() || m.activeRegionScope != nil || m.activeGroupScopeID != ""
}

// SelectType makes typeName the active resource type from the types table and
// routes: with a scope active it applies the type and opens that scope's
// resource list (the same path resourceTypeScreen.confirm uses); with no scope
// active it opens the scope table, remembering the type so the scope chosen
// there activates on it (the scope table's enter reads ActiveTypeName).
func (m *model) SelectType(typeName string) tea.Cmd {
	typeName = strings.TrimSpace(typeName)
	if typeName == "" {
		return nil
	}
	if m.scopeActive() && m.aws != nil {
		m.applyType(typeName)
		return m.startResourceList()
	}
	// No scope active: remember the type and drop into the scope table to pick
	// one. The scope table's activation reads currentResourceType, which falls
	// back to cfg.ActiveScope.ResourceType.
	m.cfg.ActiveScope.ResourceType = typeName
	return m.openContextTable(contexts.TableResources)
}

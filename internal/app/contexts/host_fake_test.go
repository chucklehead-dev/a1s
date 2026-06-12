package contexts

// fakeHost is a recording contexts.Host for package-boundary tests. It owns
// a live config and mirrors the real host's ApplyConfigMutation contract
// (cmd/a1s/context_workflows.go): clone, mutate, RefreshFromConfig on the
// bound Component, roll back on issues. Effects record into a call log.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type finishScopeDeleteCall struct {
	removedActive       bool
	modifiedActiveGroup bool
}

type fakeHost struct {
	cfg  config.Config
	comp *Component

	encryptionReady bool
	passphrase      string
	status          string
	statuses        []string
	busy            []bool
	persisted       int
	savedCreds      []config.Creds
	saveCredsErr    error
	openedSurfaces  []Overlay
	restored        []SurfaceToken
	goBacks         int
	activations     []config.ScopeRef
	activeTypeName  string
	finishCalls     []finishScopeDeleteCall
	typeCatalog     []TypeRow
	selectedTypes   []string
}

var _ Host = (*fakeHost)(nil)

// newContextsFixture builds an initialized Component bound to a fakeHost
// holding cfg. Init must succeed (no scope-index issues) for the runtime to
// exist, matching production startup.
func newContextsFixture(cfg config.Config, creds config.Creds) (*Component, *fakeHost) {
	c := New(Options{})
	h := &fakeHost{cfg: cfg, comp: &c, encryptionReady: true}
	c.Init(cfg, creds)
	return &c, h
}

func (f *fakeHost) Config() *config.Config { return &f.cfg }

func (f *fakeHost) ApplyConfigMutation(mutate func(*config.Config)) []string {
	snapshot, err := f.cfg.Clone()
	if err != nil {
		return []string{"snapshot config before mutation: " + err.Error()}
	}
	mutate(&f.cfg)
	issues := f.comp.RefreshFromConfig(&f.cfg)
	if len(issues) > 0 {
		f.cfg = snapshot
	}
	return issues
}

func (f *fakeHost) PersistConfig() { f.persisted++ }

func (f *fakeHost) SaveCreds(creds config.Creds) error {
	f.savedCreds = append(f.savedCreds, creds)
	return f.saveCredsErr
}

func (f *fakeHost) CredentialEncryptionReady() bool { return f.encryptionReady }

func (f *fakeHost) SetCredentialPassphrase(passphrase string) error {
	f.passphrase = passphrase
	return nil
}

func (f *fakeHost) Status() string { return f.status }

func (f *fakeHost) SetStatus(status string) {
	f.status = status
	f.statuses = append(f.statuses, status)
}

func (f *fakeHost) SetBusy(busy bool) tea.Cmd {
	f.busy = append(f.busy, busy)
	return nil
}

func (f *fakeHost) SpinnerView() string { return "" }

func (f *fakeHost) OpenSurface(o Overlay) SurfaceToken {
	f.openedSurfaces = append(f.openedSurfaces, o)
	return NewSurfaceToken(int(o), 0)
}

func (f *fakeHost) RestoreSurface(t SurfaceToken) { f.restored = append(f.restored, t) }

func (f *fakeHost) GoBack() tea.Cmd { f.goBacks++; return nil }

func (f *fakeHost) ActivateTarget(ref config.ScopeRef, typeName string, persist bool, fallbackStatus string) tea.Cmd {
	f.activations = append(f.activations, ref)
	return nil
}

func (f *fakeHost) ActiveTypeName() string { return f.activeTypeName }

func (f *fakeHost) RegionRuntime(id config.RegionScopeID) *RegionRuntime { return nil }

func (f *fakeHost) FinishScopeDelete(removedActive, modifiedActiveGroup bool) tea.Cmd {
	f.finishCalls = append(f.finishCalls, finishScopeDeleteCall{removedActive, modifiedActiveGroup})
	return nil
}

func (f *fakeHost) TypeCatalog() []TypeRow { return f.typeCatalog }

func (f *fakeHost) SelectType(typeName string) tea.Cmd {
	f.selectedTypes = append(f.selectedTypes, typeName)
	return nil
}

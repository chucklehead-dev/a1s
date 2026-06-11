package main

// The canonical shared test harness for cmd/a1s. Model builders, the
// pure-state drivers, and the key-press constructors live HERE — topical test
// files keep only helpers specific to their screen. (drain, the fetcher result
// adapter, stays in fake_getter_test.go next to the fake it drains.)
//
// The drivers are deliberately command-free: step/drive apply messages through
// Update and DISCARD every returned tea.Cmd, so no goroutines start and no
// async/AWS work fires. See docs/TESTING.md "Default Test Tier".

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// ---- key-press constructors -------------------------------------------------

// keyPress builds a KeyPressMsg with an explicit code plus its text, mirroring
// how the terminal driver populates the event so msg.String() matches
// production ("space", "J", "delete", …).
func keyPress(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

// keyName builds a code-only KeyPressMsg for named (non-printable) keys.
func keyName(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

// hotkey builds a printable single-char KeyPressMsg the way the runtime
// delivers one (Code rune + Text), so msg.String() matches the binding keys in
// keys.go.
func hotkey(r rune) tea.KeyPressMsg {
	return keyPress(r, string(r))
}

func spaceKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
}

func ctrlSpaceKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl}
}

// ---- pure-state drivers -------------------------------------------------------

// step applies one state-injection message (window size, a *LoadedMsg, a page,
// a detail) and returns the updated model, discarding the command. It is only
// used for messages whose Update handler is a pure state transition; tests must
// not rely on the discarded command running.
func step(m model, msg tea.Msg) model {
	next, _ := m.Update(msg)
	return next.(model)
}

// drive applies a SEQUENCE of messages through Update synchronously, threading
// the model and DISCARDING every returned Cmd — it is step() repeated, never a
// message pump. No Cmds run, so no goroutines start and no async/AWS work fires;
// this is the deterministic way to exercise the routing state machine (global
// keys → overlay vs. screen dispatch) and stale-result drops across more than one
// message. Sequences of pure state transitions are in scope; command behaviour
// (the Cmds we drop) remains out of scope, exactly as for step().
func drive(m model, msgs ...tea.Msg) model {
	for _, msg := range msgs {
		m = step(m, msg)
	}
	return m
}

// frame renders the model's current view with color stripped, yielding a
// deterministic, machine-independent plain-text frame.
func frame(m model) string {
	return ansi.Strip(m.View().Content)
}

// ---- model builders -----------------------------------------------------------

// newTestModel builds a root model with an in-memory store directed at a temp
// dir (so tests never touch real config) and a fixed terminal size.
func newTestModel(t *testing.T) model {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	m := newModel(st, config.Config{}, config.Creds{})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	return m
}

// withSession installs a fixed awsSession so header/scope render
// deterministically without touching AWS. The header derives from m.aws, so the
// session scope is the only thing to set.
func withSession(m model) model {
	m.activeTarget = config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}
	m.browseRegionScopeID = "east"
	m.activeRegionScope = contexts.NewRegionRuntime(
		config.RegionScope{
			ID:           "east",
			Alias:        "east",
			CredentialID: "sdk",
			Region:       "us-east-1",
		},
		staticProvider("sdk-key"),
		contexts.CredentialIdentity{
			CredentialID: "sdk",
			Provider:     config.CredentialProviderSDKProfile,
			AccountID:    "111111111111",
			AccountName:  "Production",
			RoleName:     "AdministratorAccess",
		},
	)
	m.aws = &awsSession{
		accountID:   "111111111111",
		accountName: "Production",
		roleName:    "AdministratorAccess",
		region:      "us-east-1",
		typeName:    "AWS::EC2::Instance",
	}
	// A fixed single-property selection (not the package default): sample
	// rows carry long Arn values, which keeps truncation goldens honest.
	m.browse.List.Cols = []string{"Arn"}
	m.propagateSize()
	return m
}

// browsing builds a model parked on the resource list with a full scope, the
// state from which browser hotkeys are live.
func browsing(t *testing.T) model {
	t.Helper()
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.overlay = overlayNone
	return m
}

// browsingWithRows is browsing() with a page of sample rows loaded and the cursor
// placed on the first row, so hotkeys whose dispatch needs a selected list row
// can run against a stable target. A fresh page leaves the table cursor at -1 in
// the harness because no navigation has occurred.
func browsingWithRows(t *testing.T) model {
	t.Helper()
	m := browsing(t)
	m.browse.List.Reset()
	m = step(m, samplePageMsg(m))
	m.browse.List.Tbl.SetCursor(0)
	return m
}

// errStub is a trivial error for driving failure paths.
type errStub string

func (e errStub) Error() string { return string(e) }

// fakeCredentialResolver implements contexts.Resolver for whole-model tests
// (the package keeps its own copy for its unit tests).
type fakeCredentialResolver struct {
	calls     map[config.CredentialID]int
	providers map[config.CredentialID]aws.CredentialsProvider
	err       error
}

func (r *fakeCredentialResolver) ResolveCredential(_ context.Context, id config.CredentialID) (contexts.CredentialResolution, error) {
	if r.calls == nil {
		r.calls = map[config.CredentialID]int{}
	}
	r.calls[id]++
	if r.err != nil {
		return contexts.CredentialResolution{}, r.err
	}
	provider := r.providers[id]
	return contexts.CredentialResolution{
		Provider: provider,
		Identity: contexts.CredentialIdentity{
			CredentialID: id,
			Provider:     config.CredentialProviderSDKProfile,
			AccountID:    "123456789012",
			AccountName:  "Production",
			RoleName:     "Admin",
		},
	}, nil
}

// fakeAssumeRoleClient implements contexts.STSAPI for whole-model resume
// tests (the package keeps its own copy).
type fakeAssumeRoleClient struct {
	inputs        []sts.AssumeRoleInput
	identityCalls int
	accountID     string
}

func (c *fakeAssumeRoleClient) AssumeRole(_ context.Context, input *sts.AssumeRoleInput, _ ...func(*sts.Options)) (*sts.AssumeRoleOutput, error) {
	c.inputs = append(c.inputs, *input)
	expires := time.Now().Add(time.Hour)
	return &sts.AssumeRoleOutput{
		Credentials: &ststypes.Credentials{
			AccessKeyId:     aws.String("assume-key"),
			SecretAccessKey: aws.String("assume-secret"),
			SessionToken:    aws.String("assume-token"),
			Expiration:      aws.Time(expires),
		},
	}, nil
}

func (c *fakeAssumeRoleClient) GetCallerIdentity(_ context.Context, _ *sts.GetCallerIdentityInput, _ ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	c.identityCalls++
	accountID := c.accountID
	if accountID == "" {
		accountID = "123456789012"
	}
	return &sts.GetCallerIdentityOutput{Account: aws.String(accountID)}, nil
}

// validSSOCreds is a fully-authorized SSO credential fixture (the package
// keeps its own copy for its unit tests).
func validSSOCreds() config.SSOCreds {
	return config.SSOCreds{
		ClientID:            "client",
		ClientSecret:        "secret",
		RegistrationExpires: time.Now().Add(time.Hour),
		AccessToken:         "access",
		RefreshToken:        "refresh",
		TokenExpires:        time.Now().Add(time.Hour),
	}
}

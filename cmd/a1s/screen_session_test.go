package main

// SSM session modal tests: hotkey gating (type, selection, read-only, plugin
// presence), overlay routing, the picker→ports→confirm flow, stale-result
// drops, and golden frames. Pure-state tier — commands are discarded; a fake
// SSMSessionAPI stands in for AWS, and sessions.LookPlugin is stubbed so no
// test depends on a session-manager-plugin install.

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeSSMAPI satisfies the providers seam so opening the modal never builds
// AWS clients (pure-state tests discard the verify/start commands anyway).
type fakeSSMAPI struct{}

func (fakeSSMAPI) DescribeInstanceInformation(_ context.Context, instanceID string) (awsclient.SSMInstanceInfo, error) {
	return awsclient.SSMInstanceInfo{InstanceID: instanceID, Managed: true, PingStatus: "Online"}, nil
}

func (fakeSSMAPI) StartSession(_ context.Context, req awsclient.SSMStartSessionRequest) (awsclient.SSMSession, error) {
	return awsclient.SSMSession{SessionID: "sess-test", StreamURL: "wss://stream", TokenValue: "tok"}, nil
}

// withFakePlugin stubs the plugin lookup for the test's duration.
func withFakePlugin(t *testing.T, present bool) {
	t.Helper()
	prev := sessions.LookPlugin
	sessions.LookPlugin = func() (string, bool) {
		if !present {
			return "", false
		}
		return "/fake/session-manager-plugin", true
	}
	t.Cleanup(func() { sessions.LookPlugin = prev })
}

// browsingInstances is browsingWithRows (already AWS::EC2::Instance) with the
// SSM provider stubbed and the plugin present.
func browsingInstances(t *testing.T) model {
	t.Helper()
	withFakePlugin(t, true)
	m := browsingWithRows(t)
	m.providers.ssm = func(*awsSession) ssmSessionAPI { return fakeSSMAPI{} }
	return m
}

// onlineVerified delivers the open-time verification result for the live
// modal generation.
func onlineVerified(m model) model {
	return step(m, sessions.VerifiedMsg{
		Gen:  m.sessions.Modal.Gen,
		Info: awsclient.SSMInstanceInfo{Managed: true, PingStatus: "Online", PlatformName: "Amazon Linux"},
	})
}

func TestSessionHotkeyOpensPickerOnInstanceRows(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))

	if m.overlay != overlaySession {
		t.Fatalf("overlay = %v after '!', want overlaySession", m.overlay)
	}
	if m.sessions.Modal.Phase != sessions.PhasePick {
		t.Fatalf("phase = %v, want the picker", m.sessions.Modal.Phase)
	}
	if got := m.sessions.Modal.Target.InstanceID; got != "bucket-alpha" {
		t.Fatalf("target = %q, want the selected row identifier", got)
	}
	if got := m.sessions.Modal.Target.RoleLabel; !strings.Contains(got, "AdministratorAccess") {
		t.Fatalf("role label = %q, want the origin credential identity", got)
	}
	if got := m.sessions.Modal.Target.Region; got != "us-east-1" {
		t.Fatalf("region = %q, want the origin scope region", got)
	}
}

func TestSessionHotkeyFallsThroughOnOtherTypes(t *testing.T) {
	m := browsingInstances(t)
	m.aws.typeName = "AWS::S3::Bucket"
	m = step(m, hotkey('!'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after '!' on a bucket, want none (key falls through)", m.overlay)
	}
}

func TestSessionHotkeyNoRowNoModal(t *testing.T) {
	m := browsingInstances(t)
	m.browse.List.Reset() // drop the rows; no selection target
	m = step(m, hotkey('!'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after '!' with no rows, want none", m.overlay)
	}
}

func TestSessionHotkeyGatedInReadOnlyMode(t *testing.T) {
	m := browsingInstances(t)
	m.readOnly = true
	m = step(m, hotkey('!'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v in read-only mode, want none", m.overlay)
	}
	if !strings.Contains(m.status, "read-only") {
		t.Fatalf("status = %q, want the read-only notice", m.status)
	}
}

func TestSessionHotkeyDegradesToInstallHintWithoutPlugin(t *testing.T) {
	withFakePlugin(t, false)
	m := browsingWithRows(t)
	m.providers.ssm = func(*awsSession) ssmSessionAPI { return fakeSSMAPI{} }
	m = step(m, hotkey('!'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v without the plugin, want none", m.overlay)
	}
	if !strings.Contains(m.status, "session-manager-plugin not found") {
		t.Fatalf("status = %q, want the install hint", m.status)
	}
}

func TestSessionHotkeySuppressedWhileFilterFocused(t *testing.T) {
	// '!' typed into the resource filter belongs to the query, not the
	// session hotkey.
	m := drive(browsingInstances(t), hotkey('/'))
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want the filter prompt", m.overlay)
	}
	m = step(m, hotkey('!'))
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v after typing '!' in the filter, want the filter prompt", m.overlay)
	}
}

func TestSessionConfirmFlowReachesStartingPhase(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))
	m = onlineVerified(m)

	// Pick shell, then confirm.
	m = drive(m, hotkey('s'), hotkey('y'))
	if m.sessions.Modal.Phase != sessions.PhaseStarting {
		t.Fatalf("phase = %v after confirm, want starting", m.sessions.Modal.Phase)
	}
	if m.overlay != overlaySession {
		t.Fatalf("overlay = %v while starting, want the session modal", m.overlay)
	}

	// StartSession lands: the modal closes and the handoff status is set.
	m = step(m, sessions.StartedMsg{
		Gen:     m.sessions.Modal.Gen,
		Session: awsclient.SSMSession{SessionID: "sess-test", StreamURL: "wss://s", TokenValue: "tok"},
	})
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after the session started, want none (terminal handoff)", m.overlay)
	}
	if !strings.Contains(m.status, "sess-test") {
		t.Fatalf("status = %q, want the session id", m.status)
	}

	// The plugin exits: the final status names kind and instance.
	m = step(m, sessions.PluginExitedMsg{SessionID: "sess-test"})
	if want := "shell session ended: bucket-alpha"; m.status != want {
		t.Fatalf("status = %q, want %q", m.status, want)
	}
}

func TestSessionConfirmBeforeVerifyDoesNotStart(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'), hotkey('s'), hotkey('y'))
	if m.sessions.Modal.Phase != sessions.PhaseConfirm {
		t.Fatalf("phase = %v, want confirm to hold until verification lands", m.sessions.Modal.Phase)
	}
}

func TestSessionStaleResultsDropped(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))
	staleGen := m.sessions.Modal.Gen

	// Esc closes the modal and bumps the generation.
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after esc, want none", m.overlay)
	}

	// The stale verification must not mutate the closed modal, and a stale
	// start must not set the handoff status.
	m = step(m, sessions.VerifiedMsg{Gen: staleGen, Info: awsclient.SSMInstanceInfo{Managed: true, PingStatus: "Online"}})
	m.status = ""
	m = step(m, sessions.StartedMsg{Gen: staleGen, Session: awsclient.SSMSession{SessionID: "late"}})
	if m.status != "" {
		t.Fatalf("status = %q after a stale StartedMsg, want untouched", m.status)
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after stale results, want none", m.overlay)
	}
}

func TestSessionUnmanagedInstanceShowsFailure(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))
	m = step(m, sessions.VerifiedMsg{Gen: m.sessions.Modal.Gen, Info: awsclient.SSMInstanceInfo{Managed: false}})
	if m.sessions.Modal.Phase != sessions.PhaseFailed {
		t.Fatalf("phase = %v for an unmanaged instance, want failed", m.sessions.Modal.Phase)
	}
	if !strings.Contains(frame(m), "not SSM-managed") {
		t.Fatal("the failure frame does not explain the unmanaged instance")
	}
}

// TestSessionStartFailureOpensErrorModal verifies that a StartSession failure
// closes the session modal and opens the app-level error modal with the full
// error text — not the truncated PhaseFailed view inside the session overlay.
func TestSessionStartFailureOpensErrorModal(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))
	m = onlineVerified(m)
	m = drive(m, hotkey('s'), hotkey('y'))
	if m.sessions.Modal.Phase != sessions.PhaseStarting {
		t.Fatalf("phase = %v, want starting before the failure lands", m.sessions.Modal.Phase)
	}

	longErr := errStub("AccessDeniedException: user is not authorized to perform: ssm:StartSession on resource: arn:aws:ec2:us-east-1:111111111111:instance/i-0abc because no identity-based policy allows the ssm:StartSession action")
	m = step(m, sessions.StartedMsg{Gen: m.sessions.Modal.Gen, Err: longErr})

	// The session modal must close.
	if m.overlay != overlayError {
		t.Fatalf("overlay = %v after start failure, want overlayError", m.overlay)
	}
	// The full error text must be in the modal reason.
	if !strings.Contains(m.errorModal.reason, "AccessDeniedException") {
		t.Errorf("errorModal.reason = %q, want the full AccessDeniedException text", m.errorModal.reason)
	}
	// Status line must NOT carry the error (no truncated one-liner).
	if strings.Contains(m.status, "AccessDeniedException") {
		t.Errorf("status = %q, want error cleared from status (it's in the modal)", m.status)
	}
}

// TestSessionSuccessStatusNotRouted verifies that a successful session start
// keeps the status-line message (session id), not the error modal.
func TestSessionSuccessStatusNotRouted(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))
	m = onlineVerified(m)
	m = drive(m, hotkey('s'), hotkey('y'))

	m = step(m, sessions.StartedMsg{
		Gen:     m.sessions.Modal.Gen,
		Session: awsclient.SSMSession{SessionID: "sess-ok", StreamURL: "wss://s", TokenValue: "tok"},
	})

	if m.overlay == overlayError {
		t.Error("overlay is error modal after a successful start — success must not open the modal")
	}
	if !strings.Contains(m.status, "sess-ok") {
		t.Errorf("status = %q, want the session id in the status line on success", m.status)
	}
}

func TestSessionModalGoldens(t *testing.T) {
	m := drive(browsingInstances(t), hotkey('!'))
	m = onlineVerified(m)
	assertGolden(t, "session/picker", frame(m))

	mPorts := drive(m, hotkey('p'))
	assertGolden(t, "session/ports", frame(mPorts))

	mConfirm := drive(mPorts, keyName(tea.KeyEnter)) // defaults 8080→80
	assertGolden(t, "session/confirm_forward", frame(mConfirm))

	mShell := drive(m, hotkey('s'))
	assertGolden(t, "session/confirm_shell", frame(mShell))
}

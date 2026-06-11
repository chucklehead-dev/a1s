package main

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestErrorModalOpensAndCloses(t *testing.T) {
	m := browsingWithRows(t)
	m.showErrorModal("Could not load resources", errors.New("denied"),
		errorModalField{Label: "operation", Value: "ListResources"})

	if m.overlay != overlayError || !strings.Contains(m.errorModal.reason, "denied") {
		t.Fatalf("error modal = %v/%q, want denied reason", m.overlay, m.errorModal.reason)
	}
	if m.status != "" {
		t.Fatalf("status = %q, want footer status cleared", m.status)
	}

	m = step(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
}

// TestErrorModalWrapsLongReason verifies that a long single-line AWS SDK error
// is word-wrapped to the modal width rather than truncated or overflowing the
// modal frame. The golden captures the exact wrap output.
func TestErrorModalWrapsLongReason(t *testing.T) {
	m := browsingWithRows(t)
	// A long AWS SDK error string with no natural line breaks — the kind that
	// would be invisibly truncated if it appeared as a status-line toast.
	longErr := errors.New("AccessDeniedException: User: arn:aws:sts::111111111111:assumed-role/AdministratorAccess/session is not authorized to perform: ssm:StartSession on resource: arn:aws:ec2:us-east-1:111111111111:instance/i-0abc because no identity-based policy allows the ssm:StartSession action")
	m.showErrorModal("Could not start SSM session", longErr,
		errorModalField{Label: "operation", Value: "StartSession"},
		errorModalField{Label: "instance", Value: "i-0abc"},
		errorModalField{Label: "region", Value: "us-east-1"},
	)

	if m.overlay != overlayError {
		t.Fatalf("overlay = %v, want error modal", m.overlay)
	}
	rendered := frame(m)
	// The full error text must be present — not truncated.
	if !strings.Contains(rendered, "AccessDeniedException") {
		t.Error("rendered frame missing AccessDeniedException — reason may be truncated")
	}
	if !strings.Contains(rendered, "ssm:StartSession") {
		t.Error("rendered frame missing 'ssm:StartSession' — reason may be truncated")
	}
	assertGolden(t, "error/long_wrapped", rendered)
}

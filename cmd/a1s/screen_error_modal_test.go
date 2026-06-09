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

package main

// A1 conflict fix: the DynamoDB query form's scan moves from ctrl+s to S
// (shift+s), freeing ctrl+s for the universal save hotkey. These tests drive
// the app-side query-form dispatch directly.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
)

func dynamoFormModel(t *testing.T) model {
	t.Helper()
	m := newTestModel(t)
	m.dynamoViewer = svcdynamo.New(svcdynamo.Options{Keys: m.browse.Session.Keys})
	m.dynamoViewer.Session = svcdynamo.NewSession(nil, "items")
	m.dynamoViewer.Phase = svcdynamo.PhaseQueryForm
	m.overlay = overlayDynamo
	return m
}

func TestDynamoQueryFormScanOnShiftS(t *testing.T) {
	m := dynamoFormModel(t)
	m.updateDynamoQueryForm(tea.KeyPressMsg{Code: 'S', Text: "S"})
	if m.dynamoViewer.Phase != svcdynamo.PhaseScanWarning {
		t.Fatalf("S should trigger the scan warning, Phase=%v", m.dynamoViewer.Phase)
	}
}

func TestDynamoQueryFormCtrlSDoesNotScan(t *testing.T) {
	m := dynamoFormModel(t)
	m.updateDynamoQueryForm(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.dynamoViewer.Phase != svcdynamo.PhaseQueryForm {
		t.Fatalf("ctrl+s must no longer scan; Phase=%v, want PhaseQueryForm", m.dynamoViewer.Phase)
	}
}

package main

import (
	"os"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
)

// *model implements svcdynamo.Host: the DynamoDB cluster's facade onto the
// root model. Every method is a one-line delegation — growth beyond that is
// facade leak (see docs/ARCHITECTURE.md).
var _ svcdynamo.Host = (*model)(nil)

func (m *model) CloseDynamoOverlay() { m.closeOverlay() }

// produceDynamoFromFile reads the picked JSON file and routes it through the
// create→confirm→PutItem path. The read-only gate already fired before the
// picker opened (updateDynamoResults). A read error surfaces as status; an
// invalid-JSON file surfaces as a status error too — no editor to reopen in
// this arm. The overlay was restored to the DynamoDB viewer before this runs.
func (m *model) produceDynamoFromFile(path string) tea.Cmd {
	body, err := os.ReadFile(path)
	if err != nil {
		m.status = "⚠ could not read file: " + err.Error()
		return nil
	}
	return m.dynamoViewer.CreateFromFile(m, body)
}

// dynamoAdapter binds the DynamoDB viewer (which takes svcdynamo.Host) onto
// the registry's screenController contract, constructed per-lookup from the
// passed model.
type dynamoAdapter struct{ m *model }

var _ screenController = dynamoAdapter{}

func (a dynamoAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.updateDynamoViewer(msg)
}

func (a dynamoAdapter) view(m *model) string { return m.dynamoViewer.View() }

func (a dynamoAdapter) setSize(w, h int) { a.m.dynamoViewer.SetSize(w, h) }

func (a dynamoAdapter) helpBindings(m *model) []key.Binding {
	return m.dynamoViewer.HelpBindings()
}

// updateDynamoViewer routes key messages to the active phase of the DynamoDB
// viewer. Text-entry focus is reported by the viewer (query form phase).
func (m *model) updateDynamoViewer(msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	v := &m.dynamoViewer
	switch v.Phase {
	case svcdynamo.PhaseQueryForm:
		return m.updateDynamoQueryForm(km)
	case svcdynamo.PhaseScanWarning:
		switch km.String() {
		case "y", "enter":
			return v.ConfirmScan(m)
		case "n", "esc":
			v.Close(m)
		}
	case svcdynamo.PhaseResults:
		return m.updateDynamoResults(km)
	case svcdynamo.PhaseSavePath:
		return v.UpdateSavePath(m, km)
	case svcdynamo.PhaseItemDetail:
		switch km.String() {
		case "esc":
			v.CloseItemDetail()
		}
	case svcdynamo.PhaseConfirmWrite:
		switch km.String() {
		case "y", "enter":
			return v.ConfirmWrite(m)
		case "n", "esc":
			v.CancelWrite(m)
		}
	case svcdynamo.PhaseWriting:
		// No keys while writing.
	case svcdynamo.PhaseEditing:
		// Editor owns the terminal; overlay hidden.
	case svcdynamo.PhaseLoadingSchema:
		if km.String() == "esc" {
			v.Close(m)
		}
	}
	return nil
}

func (m *model) updateDynamoQueryForm(km tea.KeyPressMsg) tea.Cmd {
	v := &m.dynamoViewer
	schema := v.ActiveSchema()
	switch km.String() {
	case "esc":
		v.Close(m)
	case "enter":
		return v.RunQuery(m)
	case "S":
		// Scan (cost-gated). Moved off ctrl+s to S (shift+s) so ctrl+s is free
		// for the universal save hotkey (design rule A1); S is not a value
		// character a query-form field expects (PK/SK values are typed as the
		// lowercase form), so intercepting the shifted key is safe here.
		return v.StartScan(m)
	case "tab":
		// Cycle focus: pk -> sk_op (if SK) -> sk_val (if SK) -> pk.
		// Also cycle GSI index if table has GSIs.
		m.cycleDynamoFormFocus()
	case "backspace":
		m.dynamoFormBackspace()
	default:
		// Type into the focused field.
		ch := km.String()
		if len(ch) == 1 {
			m.dynamoFormInsert(ch)
		}
	}
	_ = schema
	return nil
}

func (m *model) updateDynamoResults(km tea.KeyPressMsg) tea.Cmd {
	v := &m.dynamoViewer
	ks := km.String()
	switch {
	case ks == "up", ks == "k":
		v.CursorUp()
	case ks == "down", ks == "j":
		v.CursorDown()
	case key.Matches(km, v.Keys.Save):
		// Save the selected item JSON to a local file (ctrl+s). A read action —
		// no read-only gate.
		return v.BeginSaveItem(m)
	case ks == "U":
		// Create an item from a picked JSON file (cross-mode upload key). A
		// MUTATION, read-only-gated before the shared filepicker opens.
		if m.readOnly {
			m.SetStatus("read-only mode — writes disabled")
			return nil
		}
		return m.openFilePicker(filePickerDynamo)
	case ks == "y":
		v.OpenItemDetail()
	case ks == "e":
		if m.readOnly {
			m.SetStatus("read-only mode — writes disabled")
			return nil
		}
		return v.BeginEdit(m)
	case key.Matches(km, v.Keys.Produce):
		// Create item rides the rebindable produce binding (default '+').
		if m.readOnly {
			m.SetStatus("read-only mode — writes disabled")
			return nil
		}
		return v.BeginCreate(m)
	case ks == "m":
		return v.LoadMore(m)
	case ks == "esc":
		// Back to query form.
		v.Phase = svcdynamo.PhaseQueryForm
	}
	return nil
}

// cycleDynamoFormFocus advances focus through the query form fields.
func (m *model) cycleDynamoFormFocus() {
	v := &m.dynamoViewer
	schema := v.ActiveSchema()
	qf := &v.QueryForm
	tableSchema, _ := v.Session.SchemaCache[v.Session.TableName]

	switch qf.FocusedField {
	case "pk":
		if schema.SK != "" {
			qf.FocusedField = "sk_op"
		} else if len(tableSchema.GSIs) > 0 {
			// cycle GSI
			m.cycleDynamoGSI()
		}
		// else stay on pk
	case "sk_op":
		qf.FocusedField = "sk_val"
	case "sk_val":
		if len(tableSchema.GSIs) > 0 {
			m.cycleDynamoGSI()
		}
		qf.FocusedField = "pk"
	}
}

// cycleDynamoGSI cycles the active index: base -> GSI[0] -> GSI[1] -> ... -> base.
func (m *model) cycleDynamoGSI() {
	v := &m.dynamoViewer
	tableSchema, _ := v.Session.SchemaCache[v.Session.TableName]
	if len(tableSchema.GSIs) == 0 {
		return
	}
	current := v.QueryForm.IndexName
	if current == "" {
		v.QueryForm.IndexName = tableSchema.GSIs[0].Name
		return
	}
	for i, gsi := range tableSchema.GSIs {
		if gsi.Name == current {
			if i+1 < len(tableSchema.GSIs) {
				v.QueryForm.IndexName = tableSchema.GSIs[i+1].Name
			} else {
				v.QueryForm.IndexName = "" // back to base
			}
			return
		}
	}
	v.QueryForm.IndexName = ""
}

func (m *model) dynamoFormBackspace() {
	v := &m.dynamoViewer
	qf := &v.QueryForm
	switch qf.FocusedField {
	case "pk":
		if len(qf.PKValue) > 0 {
			qf.PKValue = qf.PKValue[:len(qf.PKValue)-1]
		}
	case "sk_op":
		if len(qf.SKOp) > 0 {
			qf.SKOp = qf.SKOp[:len(qf.SKOp)-1]
		}
	case "sk_val":
		if len(qf.SKValue) > 0 {
			qf.SKValue = qf.SKValue[:len(qf.SKValue)-1]
		}
	}
}

func (m *model) dynamoFormInsert(ch string) {
	v := &m.dynamoViewer
	qf := &v.QueryForm
	switch qf.FocusedField {
	case "pk":
		qf.PKValue += ch
	case "sk_op":
		qf.SKOp += ch
	case "sk_val":
		qf.SKValue += ch
	}
}

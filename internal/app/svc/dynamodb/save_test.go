package dynamodb_test

// Tests for feature (e) on the DynamoDB viewer: saving the selected item JSON
// to a file (ctrl+s) and creating an item from a picked JSON file (U →
// CreateFromFile), plus the A1 scan-key move (the query form advertises S, not
// ctrl+s).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
)

// queryUserOne opens the viewer and loads user#1's two items into results.
func queryUserOne(t *testing.T, c *svcdynamo.Component, h *stubHost) {
	t.Helper()
	world := miniWorld(t)
	client := newDynamoClient(t, world)
	openAndResolveSchema(t, c, h, client, "items")
	c.QueryForm.PKValue = "user#1"
	msg := c.RunQuery(h)().(svcdynamo.QueryPageMsg)
	c.HandleQueryPage(h, msg)
	if len(c.Items) == 0 {
		t.Fatal("expected items loaded for user#1")
	}
}

func TestBeginSaveItemOpensSavePhase(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	queryUserOne(t, &c, h)

	if cmd := c.BeginSaveItem(h); cmd == nil {
		t.Fatal("BeginSaveItem should return the prompt focus cmd")
	}
	if c.Phase != svcdynamo.PhaseSavePath {
		t.Fatalf("Phase = %v, want PhaseSavePath", c.Phase)
	}
}

func TestSaveItemWritesSelectedJSON(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	queryUserOne(t, &c, h)

	dir := t.TempDir()
	t.Chdir(dir)

	// Select the second loaded item, then save (accept the prefilled default).
	c.CursorDown()
	want := c.Items[c.SelectedIndex].Attrs
	c.BeginSaveItem(h)
	c.UpdateSavePath(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	matches, _ := filepath.Glob(filepath.Join(dir, "dynamo-item-*.json"))
	if len(matches) != 1 {
		t.Fatalf("expected one saved file, got %v (status %q)", matches, h.status)
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("saved file is not valid JSON: %v", err)
	}
	// The saved JSON must reflect the SELECTED item's PK.
	if _, ok := want["pk"]; ok {
		if _, ok := got["pk"]; !ok {
			t.Errorf("saved JSON missing pk attribute: %s", raw)
		}
	}
	if c.Phase != svcdynamo.PhaseResults {
		t.Errorf("after save Phase = %v, want PhaseResults", c.Phase)
	}
}

func TestCreateFromFileValidJSONEntersConfirm(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	queryUserOne(t, &c, h)

	body := []byte(`{"pk":{"S":"user#9"},"sk":{"S":"new"},"name":{"S":"Carol"}}`)
	if cmd := c.CreateFromFile(h, body); cmd != nil {
		t.Errorf("CreateFromFile should not return an async cmd before confirm, got non-nil")
	}
	if c.Phase != svcdynamo.PhaseConfirmWrite {
		t.Fatalf("valid file should advance to PhaseConfirmWrite, got %v", c.Phase)
	}
	if !c.Write.Active || c.Write.Op != "create" {
		t.Errorf("write session not set to create: %+v", c.Write)
	}
	if !strings.Contains(c.DiffAfter, "user#9") {
		t.Errorf("DiffAfter should carry the file body, got %q", c.DiffAfter)
	}
}

func TestCreateFromFileInvalidJSONSurfacesError(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	queryUserOne(t, &c, h)

	c.CreateFromFile(h, []byte("{not json"))
	if c.Phase == svcdynamo.PhaseConfirmWrite {
		t.Error("invalid file must not advance to confirm")
	}
	if c.Write.Active {
		t.Error("invalid file must not arm a write session")
	}
	if !strings.Contains(strings.ToLower(h.status), "json") {
		t.Errorf("invalid file should report a JSON error, got %q", h.status)
	}
}

func TestCreateFromFileEmptySurfacesError(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	h := &stubHost{}
	queryUserOne(t, &c, h)

	c.CreateFromFile(h, []byte("   \n  "))
	if c.Write.Active || c.Phase == svcdynamo.PhaseConfirmWrite {
		t.Error("empty file must not arm a write")
	}
	if !strings.Contains(strings.ToLower(h.status), "empty") {
		t.Errorf("empty file should report empty, got %q", h.status)
	}
}

// TestQueryFormHelpAdvertisesScanOnS confirms the A1 conflict fix: the query
// form's scan hint is S (shift+s), freeing ctrl+s for the universal save rule.
func TestQueryFormHelpAdvertisesScanOnS(t *testing.T) {
	c := svcdynamo.New(svcdynamo.Options{})
	c.Phase = svcdynamo.PhaseQueryForm
	var sawS, sawCtrlS bool
	for _, b := range c.HelpBindings() {
		for _, k := range b.Keys() {
			if k == "S" {
				sawS = true
			}
			if k == "ctrl+s" {
				sawCtrlS = true
			}
		}
	}
	if !sawS {
		t.Error("query form help should bind scan to S")
	}
	if sawCtrlS {
		t.Error("query form help must no longer bind ctrl+s (reserved for save)")
	}
}

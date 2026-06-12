package dynamodb

// save.go — feature (e): save the selected item JSON to a local file (ctrl+s,
// a READ action, no read-only gate) and create an item from a picked JSON file
// (U, a MUTATION, read-only-gated app-side before the picker opens). The save
// path prompt is an inline single-line prompt on the viewer; the file read and
// the picker overlay are app effects.

import (
	"encoding/json"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

// BeginSaveItem opens the save-path prompt for the selected item's JSON
// (ctrl+s). Save is a read action: no read-only gate. With no selected item it
// sets a status and stays in results.
func (c *Component) BeginSaveItem(h Host) tea.Cmd {
	if c.SelectedIndex < 0 || c.SelectedIndex >= len(c.Items) {
		h.SetStatus("⚠ select an item to save")
		return nil
	}
	item := c.Items[c.SelectedIndex]
	jsonBytes, err := attrsToJSON(item.Attrs)
	if err != nil {
		h.SetStatus("⚠ could not marshal item: " + err.Error())
		return nil
	}
	c.saveBody = string(jsonBytes)
	c.Phase = PhaseSavePath
	c.savePrompt.SetValue(c.defaultSaveName(item))
	h.SetStatus("save item JSON to path:")
	return c.savePrompt.Focus()
}

// defaultSaveName derives the seeded save filename from the table and the
// item's partition value.
func (c *Component) defaultSaveName(item ItemRow) string {
	return "dynamo-item-" + editbuf.SaveSlug(c.Session.TableName+"-"+item.PKValue) + ".json"
}

// UpdateSavePath drives the save-path prompt: enter writes the captured item
// JSON to the typed path; esc cancels back to results.
func (c *Component) UpdateSavePath(h Host, km tea.KeyPressMsg) tea.Cmd {
	event, cmd := c.savePrompt.Update(km)
	switch event.Kind {
	case tuiprompt.EventSubmit:
		path := strings.TrimSpace(event.Text)
		c.savePrompt.Blur()
		c.Phase = PhaseResults
		if path == "" {
			h.SetStatus("save cancelled (no path)")
			return nil
		}
		if err := editbuf.WriteNewFile(path, []byte(c.saveBody)); err != nil {
			h.SetStatus("⚠ save failed: " + err.Error())
			return nil
		}
		h.SetStatus("item JSON saved to " + path)
		return nil
	case tuiprompt.EventCancel:
		c.savePrompt.Blur()
		c.Phase = PhaseResults
		h.SetStatus("save cancelled")
		return cmd
	}
	return cmd
}

// SavePromptValue exposes the inline save prompt's text for the viewer's
// PhaseSavePath rendering.
func (c *Component) SavePromptValue() string { return c.savePrompt.Value() }

// CreateFromFile creates an item whose attributes come from a picked JSON file
// (U). Called by the app after the shared filepicker selects a path; the
// read-only gate already fired app-side before the picker opened. The file is
// validated as JSON here; an invalid/empty file surfaces as a status error —
// there is no editor to reopen in this arm (unlike the $EDITOR create). On
// success it routes through the same create→confirm→PutItem path as the editor
// create.
func (c *Component) CreateFromFile(h Host, body []byte) tea.Cmd {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		h.SetStatus("⚠ file is empty — nothing to create")
		return nil
	}
	var itemMap map[string]any
	if err := json.Unmarshal([]byte(trimmed), &itemMap); err != nil {
		h.SetStatus("⚠ file is not valid item JSON: " + err.Error())
		return nil
	}
	c.Write = WriteSession{Active: true, Op: "create", OriginalJSON: ""}
	c.Write.NewJSON = trimmed
	c.DiffBefore = ""
	c.DiffAfter = trimmed
	c.Phase = PhaseConfirmWrite
	h.SetStatus("review the item, then confirm to create")
	return nil
}

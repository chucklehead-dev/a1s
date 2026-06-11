package dynamodb

// flow_write.go — the $EDITOR→diff→confirm→PutItem write flow (edit and create).
// Split from component.go to keep file length within the 500-line revive limit.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
)

// BeginEdit starts the edit-in-$EDITOR flow for the selected item.
func (c *Component) BeginEdit(h Host) tea.Cmd {
	if c.SelectedIndex < 0 || c.SelectedIndex >= len(c.Items) {
		return nil
	}
	item := c.Items[c.SelectedIndex]
	jsonBytes, err := attrsToJSON(item.Attrs)
	if err != nil {
		h.SetStatus("⚠ could not marshal item: " + err.Error())
		return nil
	}
	origJSON := string(jsonBytes)
	header := "# edit DynamoDB item — " + c.Session.TableName + "\n" +
		"# save & close to review diff; clear file to cancel\n"
	body := header + origJSON + "\n"
	path, err := editbuf.WriteTempFile("dynamo-edit", body)
	if err != nil {
		h.SetStatus("⚠ could not create temp file: " + err.Error())
		return nil
	}
	c.Write = WriteSession{
		Active:       true,
		Op:           "edit",
		OriginalJSON: origJSON,
		TempPath:     path,
	}
	c.Phase = PhaseEditing
	h.SetStatus("")
	return EditorCmd(path)
}

// BeginCreate starts the create-in-$EDITOR flow.
func (c *Component) BeginCreate(h Host) tea.Cmd {
	schema, _ := c.Session.SchemaCache[c.Session.TableName]
	skeleton := buildCreateSkeleton(schema)
	header := "# create DynamoDB item — " + c.Session.TableName + "\n" +
		"# fill in key attributes and any additional fields, then save & close\n"
	body := header + skeleton + "\n"
	path, err := editbuf.WriteTempFile("dynamo-create", body)
	if err != nil {
		h.SetStatus("⚠ could not create temp file: " + err.Error())
		return nil
	}
	c.Write = WriteSession{
		Active:       true,
		Op:           "create",
		OriginalJSON: "",
		TempPath:     path,
	}
	c.Phase = PhaseEditing
	h.SetStatus("")
	return EditorCmd(path)
}

// HandleEditorClosed processes the editor exit for an edit or create flow.
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	if !c.Write.Active || msg.Path != c.Write.TempPath {
		return nil // stale or unrelated close
	}
	if msg.Err != nil {
		h.SetStatus("⚠ editor failed: " + msg.Err.Error())
		c.cancelWrite(h)
		return nil
	}
	raw, err := os.ReadFile(msg.Path)
	if err != nil {
		h.SetStatus("⚠ could not read edited file: " + err.Error())
		c.cancelWrite(h)
		return nil
	}
	body := editbuf.StripErrorBlock(string(raw))
	body = stripCommentLines(body)
	if strings.TrimSpace(body) == "" {
		c.cancelWrite(h)
		h.SetStatus("cancelled (empty)")
		return nil
	}
	// Validate JSON.
	var itemMap map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &itemMap); err != nil {
		annotated := editbuf.AnnotateErrors(body, "item must be valid JSON: "+err.Error())
		_ = os.WriteFile(msg.Path, []byte(annotated), 0o600)
		h.SetStatus("invalid JSON — fix and save")
		return EditorCmd(msg.Path)
	}
	newJSON := strings.TrimSpace(body)
	c.Write.NewJSON = newJSON

	// Build diff for confirm phase.
	if c.Write.Op == "edit" {
		c.DiffBefore = c.Write.OriginalJSON
		c.DiffAfter = newJSON
	} else {
		c.DiffBefore = ""
		c.DiffAfter = newJSON
	}
	c.Phase = PhaseConfirmWrite
	return nil
}

// ConfirmWrite submits the PutItem after operator confirmation.
func (c *Component) ConfirmWrite(h Host) tea.Cmd {
	if !c.Write.Active {
		return nil
	}
	newJSON := c.Write.NewJSON
	tableName := c.Session.TableName
	client := c.Session.Client
	gen := c.Gen
	c.OpID++
	opid := c.OpID
	c.Phase = PhaseWriting
	h.SetStatus("writing item…")
	return tea.Batch(h.SetBusy(true), func() tea.Msg {
		item, err := jsonToAttrs(newJSON)
		if err != nil {
			return PutItemResultMsg{Gen: gen, OpID: opid, Err: fmt.Errorf("marshal: %w", err)}
		}
		_, apiErr := client.PutItem(context.Background(), &dynamodb.PutItemInput{
			TableName: aws.String(tableName),
			Item:      item,
		})
		return PutItemResultMsg{Gen: gen, OpID: opid, Err: apiErr}
	})
}

// HandlePutItemResult handles the PutItem response.
func (c *Component) HandlePutItemResult(h Host, msg PutItemResultMsg) tea.Cmd {
	if msg.Gen != c.Gen || msg.OpID != c.OpID {
		return nil
	}
	h.SetBusy(false)
	c.clearTempFile()
	c.Write = WriteSession{}
	if msg.Err != nil {
		h.SetStatus("⚠ PutItem failed: " + msg.Err.Error())
		c.Phase = PhaseResults
		return nil
	}
	h.SetStatus("item written — refreshing…")
	c.Phase = PhaseResults
	// Re-run the query/scan so the results reflect the write.
	return c.refresh(h)
}

// CancelWrite aborts the edit/create flow.
func (c *Component) CancelWrite(h Host) {
	c.cancelWrite(h)
	h.SetStatus("cancelled")
}

func (c *Component) cancelWrite(h Host) {
	c.clearTempFile()
	c.Write = WriteSession{}
	if c.Phase == PhaseEditing || c.Phase == PhaseConfirmWrite || c.Phase == PhaseWriting {
		c.Phase = PhaseResults
	}
}

func (c *Component) clearTempFile() {
	if c.Write.TempPath != "" {
		_ = os.Remove(c.Write.TempPath)
		c.Write.TempPath = ""
	}
}

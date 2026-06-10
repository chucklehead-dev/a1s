package mutate

// Package-boundary tests for the edit-in-$EDITOR (update) flow: the open
// gate, the current-state load handoff with its stale/error/empty guards,
// and the editor-close paths into the update confirmation — including the
// IMMUTABLE warning and the semantic no-change cancel that the create flow
// doesn't have. Mirrors flow_create_test.go.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

func newEditHost() *fakeHost {
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	h.activeRef = browse.Ref{Identifier: "my-bucket"}
	return h
}

func editReady(h *fakeHost, current, provisioning string) EditReadyMsg {
	return EditReadyMsg{
		ScopeKey:     "test-scope",
		TypeName:     h.snap.TypeName,
		Identifier:   "my-bucket",
		Current:      current,
		Provisioning: provisioning,
	}
}

func TestOpenEditRequiresTarget(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	h.activeRef = browse.Ref{}

	if cmd := c.OpenEdit(h); cmd != nil || c.EditSess.Active {
		t.Error("edit without a target should be a no-op")
	}
}

func TestOpenEditLoadsCurrentState(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()

	cmd := c.OpenEdit(h)

	if cmd == nil {
		t.Fatal("edit should return the load command")
	}
	sess := c.EditSess
	if !sess.Active || !sess.Pending || sess.Identifier != "my-bucket" {
		t.Fatalf("session = %+v, want active pending edit of my-bucket", sess)
	}
	if !strings.Contains(h.lastStatus(), "loading my-bucket") {
		t.Errorf("status = %q, want loading notice", h.lastStatus())
	}
	if !h.lastBusy() {
		t.Error("spinner should arm while the state loads")
	}
}

func TestHandleEditReadyStaleDropped(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	_ = c.OpenEdit(h)

	msg := editReady(h, `{"Name":"alpha"}`, "")
	msg.Identifier = "other-resource"
	if cmd := c.HandleEditReady(h, msg); cmd != nil {
		t.Error("a stale edit load should be dropped")
	}
	if !c.EditSess.Pending {
		t.Error("stale load must not touch the pending session")
	}
}

func TestHandleEditReadyErrorShowsError(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	_ = c.OpenEdit(h)

	msg := editReady(h, "", "")
	msg.Err = errors.New("AccessDenied")
	_ = c.HandleEditReady(h, msg)

	if c.EditSess.Active {
		t.Error("a failed load should cancel the edit")
	}
	if len(h.shownErrs) != 1 || !strings.Contains(h.shownErrs[0], "Could not load resource for editing") {
		t.Errorf("shown errors = %v, want load failure", h.shownErrs)
	}
}

func TestHandleEditReadyEmptyCurrentShowsError(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	_ = c.OpenEdit(h)

	_ = c.HandleEditReady(h, editReady(h, "  ", ""))

	if c.EditSess.Active {
		t.Error("an empty current state should cancel the edit")
	}
	if len(h.shownErrs) != 1 || !strings.Contains(h.shownErrs[0], "no current state to edit") {
		t.Errorf("shown errors = %v, want empty-state failure", h.shownErrs)
	}
}

func TestHandleEditReadyOpensEditor(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	_ = c.OpenEdit(h)

	cmd := c.HandleEditReady(h, editReady(h, `{"Name":"alpha"}`, ""))

	if cmd == nil {
		t.Fatal("a matching load should launch the editor")
	}
	sess := c.EditSess
	if sess.Pending || sess.Path == "" || sess.LastHash == "" {
		t.Fatalf("session = %+v, want launched editor session", sess)
	}
	body, err := os.ReadFile(sess.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "# edit AWS::S3::Bucket — my-bucket") {
		t.Errorf("edit document missing header:\n%s", string(body))
	}
	if !strings.Contains(string(body), "Name: alpha") {
		t.Errorf("edit document missing current state:\n%s", string(body))
	}
}

// launchedEdit drives the flow to an open editor and returns the temp path.
func launchedEdit(t *testing.T, c *Component, h *fakeHost, provisioning string) string {
	t.Helper()
	_ = c.OpenEdit(h)
	if cmd := c.HandleEditReady(h, editReady(h, `{"Name":"alpha"}`, provisioning)); cmd == nil {
		t.Fatal("editor should launch")
	}
	return c.EditSess.Path
}

func TestEditEditorClosedValidOpensUpdateConfirm(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	path := launchedEdit(t, c, h, "")
	if err := os.WriteFile(path, []byte("Name: beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if c.Confirm.Kind != ConfirmUpdate || c.Confirm.Identifier != "my-bucket" {
		t.Errorf("confirm = kind %d id %q, want update of my-bucket", c.Confirm.Kind, c.Confirm.Identifier)
	}
	if !strings.Contains(c.EditSess.Patch, `"replace"`) || !strings.Contains(c.EditSess.Patch, "/Name") {
		t.Errorf("patch = %q, want a /Name replace", c.EditSess.Patch)
	}
	if c.Confirm.Immutable {
		t.Error("mutable type must not set the immutable warning")
	}
	if !h.openedOverlay(OverlayConfirm) {
		t.Error("confirm overlay should open")
	}
}

func TestEditEditorClosedImmutableFlagsConfirm(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	path := launchedEdit(t, c, h, provisioningImmutable)
	if err := os.WriteFile(path, []byte("Name: beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if !c.Confirm.Immutable {
		t.Error("IMMUTABLE provisioning should flag the update confirmation")
	}
}

func TestEditEditorClosedSemanticNoChangeCancels(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	path := launchedEdit(t, c, h, "")
	// Textually different from the seeded document (new hash) but identical
	// once parsed — the props.ErrNoChanges path, not the hash shortcut.
	if err := os.WriteFile(path, []byte("Name: alpha\n# tweak\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if c.EditSess.Active {
		t.Error("a semantic no-op should cancel the edit")
	}
	if h.lastStatus() != "edit cancelled (no changes)" {
		t.Errorf("status = %q, want no-change cancellation", h.lastStatus())
	}
}

func TestEditEditorClosedUnchangedCancels(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	path := launchedEdit(t, c, h, "")

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path}) // untouched document

	if c.EditSess.Active {
		t.Error("an unchanged document should cancel the edit")
	}
	if h.lastStatus() != "edit cancelled (no changes)" {
		t.Errorf("status = %q, want unchanged cancellation", h.lastStatus())
	}
}

func TestEditEditorClosedInvalidReopens(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	path := launchedEdit(t, c, h, "")
	if err := os.WriteFile(path, []byte("- not-a-mapping\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if cmd == nil {
		t.Fatal("invalid document should reopen the editor")
	}
	if !c.EditSess.Active {
		t.Error("session must survive the reopen")
	}
	if !strings.Contains(h.lastStatus(), "validation failed; reopening editor") {
		t.Errorf("status = %q, want reopen notice", h.lastStatus())
	}
}

func TestEditAgainUpdateReopensEditor(t *testing.T) {
	c := newCreateComponent(t)
	h := newEditHost()
	_ = launchedEdit(t, c, h, "")

	if cmd := c.EditAgainUpdate(h); cmd == nil {
		t.Error("edit-again with a live session should reopen the editor")
	}

	c.ClearEditSession()
	if cmd := c.EditAgainUpdate(h); cmd != nil {
		t.Error("edit-again without a session path should be a no-op")
	}
}

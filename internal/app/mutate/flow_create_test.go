package mutate

// Package-boundary tests for the create-in-$EDITOR flow, driven through the
// fakeHost seam and real temp files: the open gates, schema cache/load
// handoff, the NON_PROVISIONABLE block, and every editor-close path (valid,
// empty, unchanged, invalid-with-reopen, stale, editor failure). Root-model
// workflow coverage stays in cmd/a1s.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

// newCreateComponent returns a Component plus cleanup that removes any
// session temp files the test leaves behind.
func newCreateComponent(t *testing.T) *Component {
	t.Helper()
	c := New(Options{})
	t.Cleanup(func() {
		c.ClearCreateSession()
		c.ClearEditSession()
	})
	return &c
}

// cachedSchema seeds the session schema cache for the host's snapshot scope.
func cachedSchema(c *Component, h *fakeHost, provisioning string) {
	key := browse.SchemaKeyFor(h.snap.Scope, h.snap.TypeName)
	c.Session.SchemaCache[key] = SchemaEntry{Provisioning: provisioning}
}

func TestOpenCreateRequiresSession(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.HasSession = false

	if cmd := c.OpenCreate(h); cmd != nil || c.CreateSess.Active {
		t.Error("create without a session should be a no-op")
	}
}

func TestOpenCreateGroupScopeNeedsMembers(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.Scope = browse.Scope{GroupID: "g1"}

	_ = c.OpenCreate(h)

	if !strings.Contains(h.lastStatus(), "no region scopes available") {
		t.Errorf("status = %q, want missing-members gate", h.lastStatus())
	}
	if len(h.opened) != 0 {
		t.Errorf("no overlay should open, got %v", h.opened)
	}
}

func TestOpenCreateForScopeWithCachedSchemaOpensEditor(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	cachedSchema(c, h, "")

	cmd := c.OpenCreateForScope(h, h.snap.Scope)

	if cmd == nil {
		t.Fatal("cached schema should launch the editor command")
	}
	sess := c.CreateSess
	if !sess.Active || sess.Pending || sess.Path == "" || sess.LastHash == "" {
		t.Fatalf("session = %+v, want active editor session", sess)
	}
	body, err := os.ReadFile(sess.Path)
	if err != nil {
		t.Fatalf("read skeleton: %v", err)
	}
	if !strings.Contains(string(body), "enter the resource properties as YAML") {
		t.Errorf("skeleton = %q, want empty-schema placeholder", string(body))
	}
}

func TestOpenCreateForScopeBlocksNonProvisionable(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	cachedSchema(c, h, provisioningNonProvisionable)

	if cmd := c.OpenCreateForScope(h, h.snap.Scope); cmd != nil {
		t.Error("non-provisionable type should not launch the editor")
	}
	if c.CreateSess.Active {
		t.Error("blocked create should clear the session")
	}
	if !strings.Contains(h.lastStatus(), "not provisionable") {
		t.Errorf("status = %q, want non-provisionable notice", h.lastStatus())
	}
}

func TestOpenCreateForScopeLoadsSchemaWhenUncached(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")

	cmd := c.OpenCreateForScope(h, h.snap.Scope)

	if cmd == nil {
		t.Fatal("uncached schema should return the load command")
	}
	if !c.CreateSess.Active || !c.CreateSess.Pending {
		t.Fatalf("session = %+v, want active pending session", c.CreateSess)
	}
	if !strings.Contains(h.lastStatus(), "loading schema") {
		t.Errorf("status = %q, want schema-loading notice", h.lastStatus())
	}
	if !h.lastBusy() {
		t.Error("spinner should arm while the schema loads")
	}
}

func TestHandleCreateSchemaLoadedLaunchesPendingEditor(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	_ = c.OpenCreateForScope(h, h.snap.Scope)

	// Stale deliveries are dropped without touching the pending session.
	_ = c.HandleCreateSchemaLoaded(h, CreateSchemaLoadedMsg{ScopeKey: "other-scope", TypeName: h.snap.TypeName})
	_ = c.HandleCreateSchemaLoaded(h, CreateSchemaLoadedMsg{ScopeKey: "test-scope", TypeName: "AWS::Other::Type"})
	if !c.CreateSess.Pending {
		t.Fatal("stale schema deliveries must not launch the editor")
	}

	cmd := c.HandleCreateSchemaLoaded(h, CreateSchemaLoadedMsg{ScopeKey: "test-scope", TypeName: h.snap.TypeName})

	if cmd == nil {
		t.Fatal("matching schema delivery should launch the editor")
	}
	if c.CreateSess.Pending || c.CreateSess.Path == "" {
		t.Fatalf("session = %+v, want launched editor session", c.CreateSess)
	}
}

func TestHandleCreateSchemaLoadedBlocksNonProvisionable(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	_ = c.OpenCreateForScope(h, h.snap.Scope)

	cmd := c.HandleCreateSchemaLoaded(h, CreateSchemaLoadedMsg{
		ScopeKey: "test-scope", TypeName: h.snap.TypeName, Provisioning: provisioningNonProvisionable,
	})

	if cmd != nil || c.CreateSess.Active {
		t.Error("non-provisionable schema delivery should cancel the pending create")
	}
	if !strings.Contains(h.lastStatus(), "not provisionable") {
		t.Errorf("status = %q, want non-provisionable notice", h.lastStatus())
	}
}

// launchedCreate opens a create with a cached empty schema and returns the
// session temp path.
func launchedCreate(t *testing.T, c *Component, h *fakeHost) string {
	t.Helper()
	h.snap.Scope = browse.OpaqueScope("test-scope")
	cachedSchema(c, h, "")
	if cmd := c.OpenCreateForScope(h, h.snap.Scope); cmd == nil {
		t.Fatal("editor should launch")
	}
	return c.CreateSess.Path
}

func TestCreateEditorClosedValidOpensConfirm(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	path := launchedCreate(t, c, h)
	if err := os.WriteFile(path, []byte("Name: my-bucket\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if !strings.Contains(c.CreateSess.Desired, `"Name":"my-bucket"`) {
		t.Errorf("desired = %q, want validated JSON", c.CreateSess.Desired)
	}
	if c.Confirm.Kind != ConfirmCreate || !strings.Contains(c.Confirm.Summary, "Name: my-bucket") {
		t.Errorf("confirm = kind %d summary %q, want create summary", c.Confirm.Kind, c.Confirm.Summary)
	}
	if !h.openedOverlay(OverlayConfirm) {
		t.Error("confirm overlay should open")
	}
	if !c.CreateSess.Active {
		t.Error("session must survive into the confirmation")
	}
}

func TestCreateEditorClosedEmptyCancels(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	path := launchedCreate(t, c, h)
	if err := os.WriteFile(path, []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if c.CreateSess.Active {
		t.Error("empty document should cancel the create")
	}
	if h.lastStatus() != "create cancelled" {
		t.Errorf("status = %q, want create cancelled", h.lastStatus())
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("cancel should remove the temp file")
	}
}

func TestCreateEditorClosedUnchangedCancels(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	path := launchedCreate(t, c, h)

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path}) // untouched skeleton

	if c.CreateSess.Active {
		t.Error("unchanged document should cancel the create")
	}
	if h.lastStatus() != "create cancelled (no changes)" {
		t.Errorf("status = %q, want unchanged cancellation", h.lastStatus())
	}
}

func TestCreateEditorClosedInvalidReopens(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	path := launchedCreate(t, c, h)
	if err := os.WriteFile(path, []byte("- not-a-mapping\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: path})

	if cmd == nil {
		t.Fatal("invalid document should reopen the editor")
	}
	if !c.CreateSess.Active {
		t.Error("session must survive the reopen")
	}
	if !strings.Contains(h.lastStatus(), "validation failed; reopening editor") {
		t.Errorf("status = %q, want reopen notice", h.lastStatus())
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "must be a mapping") {
		t.Errorf("file should carry the annotated error, got:\n%s", string(body))
	}
}

func TestCreateEditorClosedStaleIgnored(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	_ = launchedCreate(t, c, h)

	if cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: "/tmp/some-other-file.yaml"}); cmd != nil {
		t.Error("a stale editor close should be dropped")
	}
	if !c.CreateSess.Active {
		t.Error("stale close must not touch the live session")
	}
}

func TestCreateEditorFailureCancels(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	path := launchedCreate(t, c, h)

	_ = c.HandleEditorClosed(h, EditorClosedMsg{Path: path, Err: errors.New("exit 1")})

	if c.CreateSess.Active {
		t.Error("an editor failure should cancel the create")
	}
	if !strings.Contains(h.lastStatus(), "editor failed") {
		t.Errorf("status = %q, want editor failure", h.lastStatus())
	}
}

func TestEditAgainReopensEditor(t *testing.T) {
	c := newCreateComponent(t)
	h := newFakeHost()
	_ = launchedCreate(t, c, h)

	if cmd := c.EditAgain(h); cmd == nil {
		t.Error("edit-again with a live session should reopen the editor")
	}
	if !h.openedOverlay(OverlayNone) {
		t.Error("edit-again should drop back to no overlay")
	}

	c.ClearCreateSession()
	if cmd := c.EditAgain(h); cmd != nil {
		t.Error("edit-again without a session path should be a no-op")
	}
}

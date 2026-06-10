package main

import (
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"os"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/props"
)

const confirmTestSchema = `{"properties":{"BucketName":{"type":"string"},"Tags":{"type":"array"}},"required":["BucketName"]}`

func confirmTestParsed() props.CreateSchema {
	cs, _ := props.ParseSchemaForCreate(confirmTestSchema)
	return cs
}

// ---- delete -----------------------------------------------------------------

func TestDeleteOverlayOpensSeeded(t *testing.T) {
	m := browsingWithRows(t)
	id := m.browse.List.SelectedID()
	if id == "" {
		t.Fatal("setup: no selected row")
	}
	m.openDeleteOverlay()
	if m.overlay != overlayConfirm {
		t.Fatalf("overlay = %v, want overlayConfirm", m.overlay)
	}
	if m.mutate.Confirm.Kind != mutate.ConfirmDelete {
		t.Errorf("confirm.kind = %v, want mutate.ConfirmDelete", m.mutate.Confirm.Kind)
	}
	if m.mutate.Confirm.Identifier != id {
		t.Errorf("confirm.identifier = %q, want %q", m.mutate.Confirm.Identifier, id)
	}
}

func TestDeleteOverlayNoOpWhenEmpty(t *testing.T) {
	m := browsing(t)
	m.browse.List.Reset()
	m = step(m, browse.PageMsg{Stamp: m.currentStamp()})
	cmd := m.openDeleteOverlay()
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone on an empty list", m.overlay)
	}
	if cmd != nil {
		t.Error("expected no command opening delete on an empty list")
	}
}

func TestDeleteConfirmIssuesDelete(t *testing.T) {
	m := browsingWithRows(t)
	id := m.browse.List.SelectedID()
	m.openDeleteOverlay()
	cmd := confirmAdapter{&m}.update(&m, hotkey('y'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone after confirm", m.overlay)
	}
	if !strings.Contains(m.status, "deleting") || !strings.Contains(m.status, id) {
		t.Errorf("status = %q, want it to mention deleting %q", m.status, id)
	}
	if !m.spinnerActive {
		t.Error("confirm should activate the spinner")
	}
	if cmd == nil {
		t.Error("confirm should issue a delete command")
	}
}

func TestMarkedDeleteOverlayBuildsBatchTargetsInRowOrder(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.Session.Delete.ParallelChunkSize = 2
	m.mutate.Session.Delete.IgnoreFurtherErrorsDefault = true
	m = drive(m, spaceKey())
	m.browse.List.Tbl.SetCursor(2)
	m = drive(m, spaceKey())

	cmd := m.openDeleteOverlay()

	if cmd != nil {
		t.Fatal("delete confirmation should not need an async command")
	}
	if m.overlay != overlayConfirm || m.mutate.Confirm.Kind != mutate.ConfirmDelete {
		t.Fatalf("overlay = %v kind = %v, want delete confirmation", m.overlay, m.mutate.Confirm.Kind)
	}
	if got := m.mutate.DeleteBatch.Status; got != mutate.DeleteBatchConfirming {
		t.Fatalf("delete batch status = %v, want confirming", got)
	}
	if got := m.mutate.DeleteBatch.ChunkSize; got != 2 {
		t.Fatalf("delete chunk size = %d, want config default 2", got)
	}
	if !m.mutate.DeleteBatch.IgnoreFurtherErrors {
		t.Fatal("delete ignore-further-errors default was not copied from config")
	}
	gotIDs := []string{m.mutate.DeleteBatch.Targets[0].Ref.Identifier, m.mutate.DeleteBatch.Targets[1].Ref.Identifier}
	wantIDs := []string{sampleIDs[0], sampleIDs[2]}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("batch target ids = %v, want marked row order %v", gotIDs, wantIDs)
	}
	if len(m.mutate.Confirm.DeleteRows) != 2 {
		t.Fatalf("confirm delete rows = %d, want 2", len(m.mutate.Confirm.DeleteRows))
	}
	if got := m.mutate.Confirm.View(&m); !strings.Contains(got, "2 marked resources") || !strings.Contains(got, sampleIDs[2]) {
		t.Fatalf("confirm view did not render marked target table:\n%s", got)
	}
}

func TestDeleteConfirmStartsConfiguredParallelChunk(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.Session.Delete.ParallelChunkSize = 2
	m = drive(m, spaceKey())
	m.browse.List.Tbl.SetCursor(1)
	m = drive(m, spaceKey())
	m.browse.List.Tbl.SetCursor(2)
	m = drive(m, spaceKey())
	m.openDeleteOverlay()

	cmd := confirmAdapter{&m}.update(&m, hotkey('y'))

	if cmd == nil {
		t.Fatal("confirm should launch delete commands")
	}
	if got := m.mutate.DeleteBatch.Status; got != mutate.DeleteBatchRunning {
		t.Fatalf("delete batch status = %v, want running", got)
	}
	if got := len(m.mutate.DeleteBatch.InFlight); got != 2 {
		t.Fatalf("in-flight deletes = %d, want configured chunk size 2", got)
	}
	if got := m.mutate.DeleteBatch.Next; got != 2 {
		t.Fatalf("next delete index = %d, want 2", got)
	}
}

func TestDeleteCancel(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{hotkey('n'), {Code: tea.KeyEscape}} {
		m := browsingWithRows(t)
		m.openDeleteOverlay()
		cmd := confirmAdapter{&m}.update(&m, k)
		if m.overlay != overlayNone {
			t.Errorf("overlay = %v, want overlayNone after cancel", m.overlay)
		}
		if len(m.mutate.DeleteBatch.Targets) != 0 {
			t.Errorf("delete batch survived cancel: %#v", m.mutate.DeleteBatch)
		}
		if strings.Contains(m.status, "deleting") {
			t.Errorf("cancel set a deleting status: %q", m.status)
		}
		if cmd != nil {
			t.Error("cancel should not issue a command")
		}
	}
}

func TestDeleteHotkeyOpensFromList(t *testing.T) {
	m := browsingWithRows(t)
	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if !handled {
		t.Fatal("'ctrl+d' not handled as a global hotkey on the list")
	}
	if m.overlay != overlayConfirm || m.mutate.Confirm.Kind != mutate.ConfirmDelete {
		t.Errorf("overlay = %v kind = %v, want confirm/delete", m.overlay, m.mutate.Confirm.Kind)
	}
}

func TestDeleteHotkeyWorksFromDetail(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if !handled {
		t.Fatal("'ctrl+d' should be handled on the detail view")
	}
	if m.overlay != overlayConfirm || m.mutate.Confirm.Kind != mutate.ConfirmDelete {
		t.Fatalf("overlay = %v kind = %v, want confirm/delete", m.overlay, m.mutate.Confirm.Kind)
	}
	// The confirm targets the OPEN detail resource, not a list row.
	if m.mutate.Confirm.Identifier != "i-0abc123" {
		t.Errorf("confirm.identifier = %q, want the detail resource i-0abc123", m.mutate.Confirm.Identifier)
	}
}

func TestDeleteFromDetailReturnsToList(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	m.openDeleteOverlay()
	cmd := confirmAdapter{&m}.update(&m, hotkey('y'))
	if m.state != screenResourceList {
		t.Errorf("state = %v, want screenResourceList (delete from detail steps back)", m.state)
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone", m.overlay)
	}
	if !strings.Contains(m.status, "deleting i-0abc123") || cmd == nil {
		t.Errorf("expected a deleting status + command; status=%q cmd=%v", m.status, cmd)
	}
}

// ---- create: hotkey + schema flow ------------------------------------------

func TestCreateHotkeyGatedNotOnDetail(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: '+', Text: "+"})
	if handled {
		t.Error("'+' fired from the detail view; create is list-only")
	}
}

func TestCreateHotkeyLoadsSchemaWhenUncached(t *testing.T) {
	m := browsingWithRows(t)
	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: '+', Text: "+"})
	if !handled {
		t.Fatal("'+' not handled on the list")
	}
	if !m.mutate.CreateSess.Active || !m.mutate.CreateSess.Pending {
		t.Errorf("createSess = %+v, want active+pending (awaiting schema)", m.mutate.CreateSess)
	}
	if cmd == nil {
		t.Error("expected a schema-load command")
	}
	if m.mutate.CreateSess.Path != "" {
		t.Error("no temp file should be written before the schema loads")
	}
}

func TestCreateHotkeyOpensEditorWhenSchemaCached(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.Session.SchemaCache[m.schemaKey(m.aws.typeName)] = mutate.SchemaEntry{Raw: confirmTestSchema, Parsed: confirmTestParsed()}
	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: '+', Text: "+"})
	if !handled {
		t.Fatal("'+' not handled on the list")
	}
	if m.mutate.CreateSess.Path == "" {
		t.Fatal("expected a temp file written for the editor")
	}
	defer os.Remove(m.mutate.CreateSess.Path)
	if m.mutate.CreateSess.Pending {
		t.Error("createSess.pending should be false once the editor launches")
	}
	if cmd == nil {
		t.Error("expected an editor (ExecProcess) command")
	}
	// The temp file holds the skeleton (required BucketName present).
	b, _ := os.ReadFile(m.mutate.CreateSess.Path)
	if !strings.Contains(string(b), "BucketName") {
		t.Errorf("skeleton missing required property:\n%s", b)
	}
}

func TestCreateFromGroupOpensTargetSelection(t *testing.T) {
	m, _, west := groupedEditModel(t)
	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: '+', Text: "+"})
	if !handled {
		t.Fatal("'+' not handled on the grouped list")
	}
	if m.overlay != overlayCreateTarget {
		t.Fatalf("overlay = %v, want overlayCreateTarget", m.overlay)
	}
	if m.mutate.CreateSess.Active {
		t.Fatal("create session should not start before selecting a RegionScope")
	}
	if m.mutate.CreateTarget.ItemCount() != 2 {
		t.Fatalf("create target items = %d, want 2", m.mutate.CreateTarget.ItemCount())
	}
	m.mutate.CreateTarget.Select(1)
	cmd := m.mutate.UpdateCreateTarget(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed after target selection", m.overlay)
	}
	if !m.mutate.CreateSess.Active || !m.mutate.CreateSess.Pending {
		t.Fatalf("createSess = %+v, want active pending", m.mutate.CreateSess)
	}
	if got := m.mutate.CreateSess.ScopeKey; got != west.CacheKey() {
		t.Fatalf("createSess.scopeKey = %q, want %q", got, west.CacheKey())
	}
	if cmd == nil {
		t.Fatal("expected schema load command after target selection")
	}
}

func TestCreateSchemaLoadedStartsEditor(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.CreateSess = mutate.CreateSession{Active: true, Pending: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey()}
	next, cmd := m.Update(mutate.CreateSchemaLoadedMsg{ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName, Schema: confirmTestSchema})
	m = next.(model)
	if m.mutate.CreateSess.Path == "" {
		t.Fatal("editor temp file not written after schema load")
	}
	defer os.Remove(m.mutate.CreateSess.Path)
	if m.mutate.CreateSess.Pending {
		t.Error("pending should clear once the editor launches")
	}
	if cmd == nil {
		t.Error("expected an editor command after schema load")
	}
	if _, ok := m.mutate.Session.SchemaCache[m.schemaKey(m.aws.typeName)]; !ok {
		t.Error("schema not cached")
	}
}

func TestCreateSchemaLoadedUsesSelectedGroupOrigin(t *testing.T) {
	m, east, west := groupedEditModel(t)
	m.mutate.CreateSess = mutate.CreateSession{
		Active:      true,
		Pending:     true,
		TypeName:    m.aws.typeName,
		TargetScope: west,
		ScopeKey:    west.CacheKey(),
	}
	if cmd := m.mutate.HandleCreateSchemaLoaded(&m, mutate.CreateSchemaLoadedMsg{
		ScopeKey: east.CacheKey(), TypeName: m.aws.typeName, Schema: confirmTestSchema,
	}); cmd != nil {
		t.Fatal("stale schema load from another origin should not launch the editor")
	}
	if m.mutate.CreateSess.Path != "" {
		t.Fatal("stale schema load wrote an editor file")
	}

	cmd := m.mutate.HandleCreateSchemaLoaded(&m, mutate.CreateSchemaLoadedMsg{
		ScopeKey: west.CacheKey(), TypeName: m.aws.typeName, Schema: confirmTestSchema,
	})
	if cmd == nil {
		t.Fatal("expected editor command for selected origin schema")
	}
	if m.mutate.CreateSess.Path == "" {
		t.Fatal("editor temp file not written after selected origin schema load")
	}
	defer os.Remove(m.mutate.CreateSess.Path)
	if _, ok := m.mutate.Session.SchemaCache[schemaKeyForScope(west, m.aws.typeName)]; !ok {
		t.Fatal("schema was not cached under the selected origin")
	}
	if _, ok := m.mutate.Session.SchemaCache[schemaKeyForScope(east, m.aws.typeName)]; ok {
		t.Fatal("schema from stale origin should not be cached")
	}
}

func TestSubmitCreateAttributesMutationToSelectedGroupOrigin(t *testing.T) {
	m, _, west := groupedEditModel(t)
	mut := &fakeResourceMutator{createToken: "tok-c", createID: "created-id"}
	m.providers.mutator = func(*awsSession) resourceMutator { return mut }
	path := newCreateSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	m.mutate.CreateSess.TargetScope = west
	m.mutate.CreateSess.ScopeKey = west.CacheKey()
	m.mutate.CreateSess.Desired = `{"BucketName":"b"}`

	cmd := m.mutate.SubmitCreate(&m)
	if cmd == nil {
		t.Fatal("expected submitCreate to issue a command")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("submitCreate command = %T len=%d, want two-command batch", msg, len(batch))
	}
	createMsg := batch[1]()
	started, ok := createMsg.(mutate.MutationStartedMsg)
	if !ok {
		t.Fatalf("create command returned %T, want mutate.MutationStartedMsg", createMsg)
	}
	if got := started.ScopeKey; got != west.CacheKey() {
		t.Fatalf("mutation scopeKey = %q, want %q", got, west.CacheKey())
	}
	if mut.gotDesired != m.mutate.CreateSess.Desired {
		t.Fatalf("mutator desired = %q, want %q", mut.gotDesired, m.mutate.CreateSess.Desired)
	}
}

// ---- create: editor-close validation loop ----------------------------------

// newCreateSess writes body to a temp file and seeds an active create session
// (with the confirm-test schema) on m, returning the temp path.
func newCreateSess(m *model, body string) string {
	path, _ := editbuf.WriteTempFile("create", body)
	scope := m.browseScope()
	m.mutate.CreateSess = mutate.CreateSession{
		Active:      true,
		TypeName:    m.aws.typeName,
		TargetScope: scope,
		ScopeKey:    scope.CacheKey(),
		Path:        path,
		Schema:      confirmTestSchema,
		Parsed:      confirmTestParsed(),
	}
	return path
}

func TestEditorClosedValidOpensConfirm(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: my-bucket\n")
	defer os.Remove(path)
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if m.overlay != overlayConfirm || m.mutate.Confirm.Kind != mutate.ConfirmCreate {
		t.Fatalf("overlay = %v kind = %v, want confirm/create", m.overlay, m.mutate.Confirm.Kind)
	}
	if m.mutate.CreateSess.Desired == "" || !strings.Contains(m.mutate.CreateSess.Desired, "my-bucket") {
		t.Errorf("desired = %q, want the validated JSON", m.mutate.CreateSess.Desired)
	}
	if cmd != nil {
		t.Error("valid close should open the confirm overlay, not reissue a command")
	}
}

func TestEditorClosedInvalidReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "Tags: []\n") // missing required BucketName
	defer os.Remove(path)
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if cmd == nil {
		t.Error("invalid close should reopen the editor")
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone while reopening", m.overlay)
	}
	if m.mutate.CreateSess.LastHash == "" {
		t.Error("lastHash not recorded for the no-change guard")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), editbuf.ErrBlockStart) {
		t.Errorf("file not annotated with errors:\n%s", b)
	}
}

// TestEditorClosedUneditedSkeletonCancels is the regression for the "first
// unedited close reopens, second cancels" bug: startCreateEditor records the
// skeleton hash as the baseline, so closing the editor WITHOUT any edit cancels on
// the FIRST close — even though the placeholder skeleton would fail validation.
func TestEditorClosedUneditedSkeletonCancels(t *testing.T) {
	m := browsingWithRows(t)
	// Seed a session with a schema whose skeleton would fail validation (required
	// BucketName left as an empty placeholder), then open the editor for real.
	m.mutate.CreateSess = mutate.CreateSession{
		Active:   true,
		TypeName: m.aws.typeName,
		ScopeKey: m.browseScopeKey(),
		Schema:   confirmTestSchema,
		Parsed:   confirmTestParsed(),
	}
	if cmd := m.mutate.StartCreateEditor(&m); cmd == nil {
		t.Fatal("startCreateEditor should return an editor command")
	}
	path := m.mutate.CreateSess.Path
	if path == "" {
		t.Fatal("no temp file written")
	}
	// Close without editing the skeleton.
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Error("an unedited skeleton must cancel on the FIRST close, not reopen")
	}
	if m.mutate.CreateSess.Active {
		t.Error("createSess should be cleared")
	}
	if !strings.Contains(m.status, "cancel") {
		t.Errorf("status = %q, want a cancel notice", m.status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("temp file should be removed on cancel")
	}
}

func TestEditorClosedEmptyCancels(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "\n   \n")
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Error("empty document should cancel, not reopen")
	}
	if m.mutate.CreateSess.Active {
		t.Error("createSess should be cleared on cancel")
	}
	if !strings.Contains(m.status, "cancel") {
		t.Errorf("status = %q, want a cancel notice", m.status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("temp file should be removed on cancel")
	}
}

func TestEditorClosedNoChangeCancels(t *testing.T) {
	m := browsingWithRows(t)
	body := "BucketName: x\n"
	path := newCreateSess(&m, body)
	m.mutate.CreateSess.LastHash = editbuf.BodyHash(body) // simulate a prior errored reopen, unchanged
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Error("unchanged document after an error should cancel, not loop")
	}
	if m.mutate.CreateSess.Active {
		t.Error("createSess should be cleared")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("temp file should be removed on cancel")
	}
}

func TestEditorClosedStaleDropped(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: x\n")
	defer os.Remove(path)
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: "/some/other/path"})
	if cmd != nil {
		t.Error("a stale editor close (wrong path) should be a no-op")
	}
	if !m.mutate.CreateSess.Active || m.mutate.CreateSess.Path != path {
		t.Error("a stale close mutated the active session")
	}
}

// ---- create: confirm actions -----------------------------------------------

func TestCreateConfirmSubmits(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.CreateSess = mutate.CreateSession{Active: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey(), Desired: `{"BucketName":"b"}`}
	m.overlay = overlayConfirm
	m.mutate.Confirm.OpenCreate(m.aws.typeName, "BucketName: my-bucket\n")
	cmd := confirmAdapter{&m}.update(&m, hotkey('y'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone after submit", m.overlay)
	}
	if !strings.Contains(m.status, "creating") {
		t.Errorf("status = %q, want a creating notice", m.status)
	}
	if !m.spinnerActive || cmd == nil {
		t.Error("submit should activate the spinner and issue a create command")
	}
}

func TestCreateConfirmEditAgain(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	m.mutate.CreateSess.Desired = `{"BucketName":"b"}`
	m.overlay = overlayConfirm
	m.mutate.Confirm.OpenCreate(m.aws.typeName, "BucketName: my-bucket\n")
	cmd := confirmAdapter{&m}.update(&m, hotkey('e'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone while reopening", m.overlay)
	}
	if cmd == nil {
		t.Error("edit-again should reopen the editor")
	}
	if m.mutate.CreateSess.Path != path {
		t.Error("edit-again should reuse the same temp file")
	}
}

func TestCreateConfirmCancelRemovesTempFile(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: b\n")
	m.overlay = overlayConfirm
	m.mutate.Confirm.OpenCreate(m.aws.typeName, "BucketName: my-bucket\n")
	cmd := confirmAdapter{&m}.update(&m, hotkey('n'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone after cancel", m.overlay)
	}
	if m.mutate.CreateSess.Active {
		t.Error("createSess should be cleared on cancel")
	}
	if cmd != nil {
		t.Error("cancel should not issue a command")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("temp file should be removed on cancel")
	}
}

// ---- mutation result handlers ----------------------------------------------

func TestMutationStartedArmsWaiter(t *testing.T) {
	m := browsingWithRows(t)
	next, cmd := m.Update(mutate.MutationStartedMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "id", Token: "tok",
	})
	m = next.(model)
	if !m.spinnerActive {
		t.Error("a started mutation with a token should keep the spinner active")
	}
	if cmd == nil {
		t.Error("expected the waiter command")
	}
}

func TestMutationStartedNoTokenRefreshes(t *testing.T) {
	m := browsingWithRows(t)
	gen := m.gen
	next, cmd := m.Update(mutate.MutationStartedMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "id", Token: "",
	})
	m = next.(model)
	if !strings.Contains(m.status, "submitted") {
		t.Errorf("status = %q, want a submitted notice", m.status)
	}
	if m.gen != gen+1 {
		t.Errorf("gen = %d, want %d (refresh bumps it)", m.gen, gen+1)
	}
	if cmd == nil {
		t.Error("expected a refresh command")
	}
}

func TestMutationStartedKeepsSessionForRecovery(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	next, cmd := m.Update(mutate.MutationStartedMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "id", Token: "tok", SourcePath: path,
	})
	m = next.(model)
	// The session + temp file must survive the async wait so a failure can reopen.
	if !m.mutate.CreateSess.Active {
		t.Error("a started create must keep its session alive for async-failure recovery")
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("the temp file must survive until the terminal result")
	}
	if cmd == nil || !m.spinnerActive {
		t.Error("started should arm the waiter and keep the spinner active")
	}
}

func TestMutationDoneSuccessClearsCreateSession(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: b\n")
	next, _ := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "id", SourcePath: path,
	})
	m = next.(model)
	if m.mutate.CreateSess.Active {
		t.Error("a successful create should clear the session")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a successful create should remove the temp file")
	}
}

func TestMutationDoneCreateAcceptsSelectedGroupOrigin(t *testing.T) {
	m, east, west := groupedEditModel(t)
	path := newCreateSess(&m, "BucketName: b\n")
	m.mutate.CreateSess.TargetScope = west
	m.mutate.CreateSess.ScopeKey = west.CacheKey()

	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: east.CacheKey(), TypeName: m.aws.typeName,
		Identifier: "wrong", SourcePath: path,
	})
	m = next.(model)
	if cmd != nil || !m.mutate.CreateSess.Active {
		t.Fatal("stale create completion from another origin should be dropped")
	}

	next, cmd = m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: west.CacheKey(), TypeName: m.aws.typeName,
		Identifier: "created", SourcePath: path,
	})
	m = next.(model)
	if m.mutate.CreateSess.Active {
		t.Fatal("successful create from selected origin should clear the session")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("successful create should remove the temp file")
	}
	if !strings.Contains(m.status, "created created") {
		t.Fatalf("status = %q, want created created", m.status)
	}
	if cmd == nil {
		t.Fatal("successful create should refresh the visible group list")
	}
}

// TestMutationDoneAsyncCreateFailureReopens is the smoke-test #9 regression: a
// duplicate resource is accepted by CreateResource and only fails during the
// waiter (mutate.MutationDoneMsg), so the editor must reopen with the failure annotated
// rather than just dropping the user's document.
func TestMutationDoneAsyncCreateFailureReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: dup\n")
	defer os.Remove(path)
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "dup", Err: errors.New("waiter state transitioned to Failure"), SourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("an async create failure should reopen the editor")
	}
	if !m.mutate.CreateSess.Active {
		t.Error("the create session must stay active for the reopen")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), editbuf.ErrBlockStart) || !strings.Contains(string(b), "Failure") {
		t.Errorf("temp file not annotated with the async failure:\n%s", b)
	}
}

func TestMutationDoneSuccessRefreshes(t *testing.T) {
	m := browsingWithRows(t)
	gen := m.gen
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "my-id",
	})
	m = next.(model)
	if !strings.Contains(m.status, "created my-id") {
		t.Errorf("status = %q, want 'created my-id'", m.status)
	}
	if m.gen != gen+1 || cmd == nil {
		t.Error("success should refresh the list (bump gen + command)")
	}
}

func TestMutationDoneFailureSurfaces(t *testing.T) {
	m := browsingWithRows(t)
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "id", Err: errors.New("provisioning failed"),
	})
	m = next.(model)
	if m.overlay != overlayError || !strings.Contains(m.errorModal.reason, "provisioning failed") {
		t.Fatalf("error modal = %v/%q, want provisioning failure", m.overlay, m.errorModal.reason)
	}
	if !containsErrorField(m.errorModal.fields, "operation", "CreateResource") ||
		!containsErrorField(m.errorModal.fields, "identifier", "id") {
		t.Errorf("error fields = %#v, want operation and identifier context", m.errorModal.fields)
	}
	if cmd != nil {
		t.Error("a failed mutation should not refresh the list")
	}
}

func TestMutationDoneStaleDropped(t *testing.T) {
	m := browsingWithRows(t)
	m.status = "unchanged"
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen - 1, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "id",
	})
	m = next.(model)
	if m.status != "unchanged" {
		t.Errorf("stale done msg changed status to %q", m.status)
	}
	if cmd != nil {
		t.Error("stale done msg should not issue a command")
	}
}

// TestMutationStartErrWithoutSessionSurfaces pins handleMutationStartErr's
// error-modal fall-through: a synchronous rejection with no live create/edit
// session (nothing to reopen) surfaces in the shared error modal.
func TestMutationStartErrWithoutSessionSurfaces(t *testing.T) {
	m := browsingWithRows(t)
	next, _ := m.Update(mutate.MutationStartErrMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Err: errors.New("access denied"),
	})
	m = next.(model)
	if m.overlay != overlayError || !strings.Contains(m.errorModal.reason, "access denied") {
		t.Fatalf("error modal = %v/%q, want access denied", m.overlay, m.errorModal.reason)
	}
	if !containsErrorField(m.errorModal.fields, "operation", "CreateResource") {
		t.Errorf("error fields = %#v, want create operation context", m.errorModal.fields)
	}
}

func TestMutationStartErrCreateReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	next, cmd := m.Update(mutate.MutationStartErrMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Err: errors.New("server rejected"), SourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("a create submit error should reopen the editor")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), editbuf.ErrBlockStart) || !strings.Contains(string(b), "server rejected") {
		t.Errorf("file not annotated with the submit error:\n%s", b)
	}
}

// TestCreateRebindReachesDispatch proves the '+' create hotkey dispatch consults
// the keymap (key.Matches), not a literal: rebinding create to 'X' makes 'X'
// start the flow and retires '+'. (Create opens the editor, not an overlay, so it
// can't ride TestRebindReachesDispatchAllActions's overlay assertion.)
func TestCreateRebindReachesDispatch(t *testing.T) {
	m := browsingWithRows(t)
	m.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"create": {"X"}})
	if _, handled := m.handleGlobalKeys(hotkey('X')); !handled || !m.mutate.CreateSess.Active {
		t.Errorf("rebound create key 'X' did not start the flow (handled=%v active=%v)", handled, m.mutate.CreateSess.Active)
	}

	m2 := browsingWithRows(t)
	m2.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"create": {"X"}})
	if _, handled := m2.handleGlobalKeys(hotkey('+')); handled {
		t.Error("default '+' still triggered create after rebind (dispatch uses a literal, not key.Matches)")
	}
}

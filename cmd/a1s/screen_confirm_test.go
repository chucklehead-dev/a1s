package main

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/props"
)

// keyPress builds a printable single-char KeyPressMsg (mirrors hotkey in
// dispatch_test.go) for driving the confirm overlay's literal-key switch.
func keyConfirm(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

const confirmTestSchema = `{"properties":{"BucketName":{"type":"string"},"Tags":{"type":"array"}},"required":["BucketName"]}`

func confirmTestParsed() props.CreateSchema {
	cs, _ := props.ParseSchemaForCreate(confirmTestSchema)
	return cs
}

// ---- delete -----------------------------------------------------------------

func TestDeleteOverlayOpensSeeded(t *testing.T) {
	m := browsingWithRows(t)
	id := m.resourceList.selectedID()
	if id == "" {
		t.Fatal("setup: no selected row")
	}
	m.openDeleteOverlay()
	if m.overlay != overlayConfirm {
		t.Fatalf("overlay = %v, want overlayConfirm", m.overlay)
	}
	if m.confirm.kind != confirmDelete {
		t.Errorf("confirm.kind = %v, want confirmDelete", m.confirm.kind)
	}
	if m.confirm.identifier != id {
		t.Errorf("confirm.identifier = %q, want %q", m.confirm.identifier, id)
	}
}

func TestDeleteOverlayNoOpWhenEmpty(t *testing.T) {
	m := browsing(t)
	m.resourceList.reset()
	m = step(m, resourcesPageMsg{gen: m.gen, typeName: m.aws.typeName, scopeKey: m.browseScopeKey()})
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
	id := m.resourceList.selectedID()
	m.openDeleteOverlay()
	cmd := m.confirm.update(&m, keyConfirm('y'))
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
	m.cfg.Delete.ParallelChunkSize = 2
	m.cfg.Delete.IgnoreFurtherErrorsDefault = true
	m = drive(m, spaceKey())
	m.resourceList.tbl.SetCursor(2)
	m = drive(m, spaceKey())

	cmd := m.openDeleteOverlay()

	if cmd != nil {
		t.Fatal("delete confirmation should not need an async command")
	}
	if m.overlay != overlayConfirm || m.confirm.kind != confirmDelete {
		t.Fatalf("overlay = %v kind = %v, want delete confirmation", m.overlay, m.confirm.kind)
	}
	if got := m.deleteBatch.Status; got != deleteBatchConfirming {
		t.Fatalf("delete batch status = %v, want confirming", got)
	}
	if got := m.deleteBatch.ChunkSize; got != 2 {
		t.Fatalf("delete chunk size = %d, want config default 2", got)
	}
	if !m.deleteBatch.IgnoreFurtherErrors {
		t.Fatal("delete ignore-further-errors default was not copied from config")
	}
	gotIDs := []string{m.deleteBatch.Targets[0].Ref.identifier, m.deleteBatch.Targets[1].Ref.identifier}
	wantIDs := []string{sampleIDs[0], sampleIDs[2]}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("batch target ids = %v, want marked row order %v", gotIDs, wantIDs)
	}
	if len(m.confirm.deleteRows) != 2 {
		t.Fatalf("confirm delete rows = %d, want 2", len(m.confirm.deleteRows))
	}
	if got := m.confirm.view(&m); !strings.Contains(got, "2 marked resources") || !strings.Contains(got, sampleIDs[2]) {
		t.Fatalf("confirm view did not render marked target table:\n%s", got)
	}
}

func TestDeleteConfirmStartsConfiguredParallelChunk(t *testing.T) {
	m := browsingWithRows(t)
	m.cfg.Delete.ParallelChunkSize = 2
	m = drive(m, spaceKey())
	m.resourceList.tbl.SetCursor(1)
	m = drive(m, spaceKey())
	m.resourceList.tbl.SetCursor(2)
	m = drive(m, spaceKey())
	m.openDeleteOverlay()

	cmd := m.confirm.update(&m, keyConfirm('y'))

	if cmd == nil {
		t.Fatal("confirm should launch delete commands")
	}
	if got := m.deleteBatch.Status; got != deleteBatchRunning {
		t.Fatalf("delete batch status = %v, want running", got)
	}
	if got := len(m.deleteBatch.InFlight); got != 2 {
		t.Fatalf("in-flight deletes = %d, want configured chunk size 2", got)
	}
	if got := m.deleteBatch.Next; got != 2 {
		t.Fatalf("next delete index = %d, want 2", got)
	}
}

func TestDeleteCancel(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{keyConfirm('n'), {Code: tea.KeyEscape}} {
		m := browsingWithRows(t)
		m.openDeleteOverlay()
		cmd := m.confirm.update(&m, k)
		if m.overlay != overlayNone {
			t.Errorf("overlay = %v, want overlayNone after cancel", m.overlay)
		}
		if len(m.deleteBatch.Targets) != 0 {
			t.Errorf("delete batch survived cancel: %#v", m.deleteBatch)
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
	if m.overlay != overlayConfirm || m.confirm.kind != confirmDelete {
		t.Errorf("overlay = %v kind = %v, want confirm/delete", m.overlay, m.confirm.kind)
	}
}

func TestDeleteHotkeyWorksFromDetail(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.resourceDtl.reset("i-0abc123")
	_, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if !handled {
		t.Fatal("'ctrl+d' should be handled on the detail view")
	}
	if m.overlay != overlayConfirm || m.confirm.kind != confirmDelete {
		t.Fatalf("overlay = %v kind = %v, want confirm/delete", m.overlay, m.confirm.kind)
	}
	// The confirm targets the OPEN detail resource, not a list row.
	if m.confirm.identifier != "i-0abc123" {
		t.Errorf("confirm.identifier = %q, want the detail resource i-0abc123", m.confirm.identifier)
	}
}

func TestDeleteFromDetailReturnsToList(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.resourceDtl.reset("i-0abc123")
	m.openDeleteOverlay()
	cmd := m.confirm.update(&m, keyConfirm('y'))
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
	m.resourceDtl.reset("i-0abc123")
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
	if !m.createSess.active || !m.createSess.pending {
		t.Errorf("createSess = %+v, want active+pending (awaiting schema)", m.createSess)
	}
	if cmd == nil {
		t.Error("expected a schema-load command")
	}
	if m.createSess.path != "" {
		t.Error("no temp file should be written before the schema loads")
	}
}

func TestCreateHotkeyOpensEditorWhenSchemaCached(t *testing.T) {
	m := browsingWithRows(t)
	m.createSchemaCache[m.schemaKey(m.aws.typeName)] = createSchemaEntry{raw: confirmTestSchema, parsed: confirmTestParsed()}
	cmd, handled := m.handleGlobalKeys(tea.KeyPressMsg{Code: '+', Text: "+"})
	if !handled {
		t.Fatal("'+' not handled on the list")
	}
	if m.createSess.path == "" {
		t.Fatal("expected a temp file written for the editor")
	}
	defer os.Remove(m.createSess.path)
	if m.createSess.pending {
		t.Error("createSess.pending should be false once the editor launches")
	}
	if cmd == nil {
		t.Error("expected an editor (ExecProcess) command")
	}
	// The temp file holds the skeleton (required BucketName present).
	b, _ := os.ReadFile(m.createSess.path)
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
	if m.createSess.active {
		t.Fatal("create session should not start before selecting a RegionScope")
	}
	if len(m.createTarget.list.Items()) != 2 {
		t.Fatalf("create target items = %d, want 2", len(m.createTarget.list.Items()))
	}
	m.createTarget.list.Select(1)
	cmd := m.createTarget.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed after target selection", m.overlay)
	}
	if !m.createSess.active || !m.createSess.pending {
		t.Fatalf("createSess = %+v, want active pending", m.createSess)
	}
	if got := m.createSess.scopeKey; got != west.cacheKey() {
		t.Fatalf("createSess.scopeKey = %q, want %q", got, west.cacheKey())
	}
	if cmd == nil {
		t.Fatal("expected schema load command after target selection")
	}
}

func TestCreateSchemaLoadedStartsEditor(t *testing.T) {
	m := browsingWithRows(t)
	m.createSess = createSession{active: true, pending: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey()}
	next, cmd := m.Update(createSchemaLoadedMsg{scopeKey: m.browseScopeKey(), typeName: m.aws.typeName, schema: confirmTestSchema})
	m = next.(model)
	if m.createSess.path == "" {
		t.Fatal("editor temp file not written after schema load")
	}
	defer os.Remove(m.createSess.path)
	if m.createSess.pending {
		t.Error("pending should clear once the editor launches")
	}
	if cmd == nil {
		t.Error("expected an editor command after schema load")
	}
	if _, ok := m.createSchemaCache[m.schemaKey(m.aws.typeName)]; !ok {
		t.Error("schema not cached")
	}
}

func TestCreateSchemaLoadedUsesSelectedGroupOrigin(t *testing.T) {
	m, east, west := groupedEditModel(t)
	m.createSess = createSession{
		active:      true,
		pending:     true,
		typeName:    m.aws.typeName,
		targetScope: west,
		scopeKey:    west.cacheKey(),
	}
	if cmd := m.handleCreateSchemaLoaded(createSchemaLoadedMsg{
		scopeKey: east.cacheKey(), typeName: m.aws.typeName, schema: confirmTestSchema,
	}); cmd != nil {
		t.Fatal("stale schema load from another origin should not launch the editor")
	}
	if m.createSess.path != "" {
		t.Fatal("stale schema load wrote an editor file")
	}

	cmd := m.handleCreateSchemaLoaded(createSchemaLoadedMsg{
		scopeKey: west.cacheKey(), typeName: m.aws.typeName, schema: confirmTestSchema,
	})
	if cmd == nil {
		t.Fatal("expected editor command for selected origin schema")
	}
	if m.createSess.path == "" {
		t.Fatal("editor temp file not written after selected origin schema load")
	}
	defer os.Remove(m.createSess.path)
	if _, ok := m.createSchemaCache[schemaKeyForScope(west, m.aws.typeName)]; !ok {
		t.Fatal("schema was not cached under the selected origin")
	}
	if _, ok := m.createSchemaCache[schemaKeyForScope(east, m.aws.typeName)]; ok {
		t.Fatal("schema from stale origin should not be cached")
	}
}

func TestSubmitCreateAttributesMutationToSelectedGroupOrigin(t *testing.T) {
	m, _, west := groupedEditModel(t)
	mut := &fakeResourceMutator{createToken: "tok-c", createID: "created-id"}
	m.providers.mutator = func(*awsSession) resourceMutator { return mut }
	path := newCreateSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	m.createSess.targetScope = west
	m.createSess.scopeKey = west.cacheKey()
	m.createSess.desired = `{"BucketName":"b"}`

	cmd := m.submitCreate()
	if cmd == nil {
		t.Fatal("expected submitCreate to issue a command")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("submitCreate command = %T len=%d, want two-command batch", msg, len(batch))
	}
	createMsg := batch[1]()
	started, ok := createMsg.(mutationStartedMsg)
	if !ok {
		t.Fatalf("create command returned %T, want mutationStartedMsg", createMsg)
	}
	if got := started.scopeKey; got != west.cacheKey() {
		t.Fatalf("mutation scopeKey = %q, want %q", got, west.cacheKey())
	}
	if mut.gotDesired != m.createSess.desired {
		t.Fatalf("mutator desired = %q, want %q", mut.gotDesired, m.createSess.desired)
	}
}

// ---- create: editor-close validation loop ----------------------------------

// newCreateSess writes body to a temp file and seeds an active create session
// (with the confirm-test schema) on m, returning the temp path.
func newCreateSess(m *model, body string) string {
	path, _ := writeCreateTempFile(body)
	scope := m.browseScope()
	m.createSess = createSession{
		active:      true,
		typeName:    m.aws.typeName,
		targetScope: scope,
		scopeKey:    scope.cacheKey(),
		path:        path,
		schema:      confirmTestSchema,
		parsed:      confirmTestParsed(),
	}
	return path
}

func TestEditorClosedValidOpensConfirm(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: my-bucket\n")
	defer os.Remove(path)
	cmd := m.handleEditorClosed(editorClosedMsg{path: path})
	if m.overlay != overlayConfirm || m.confirm.kind != confirmCreate {
		t.Fatalf("overlay = %v kind = %v, want confirm/create", m.overlay, m.confirm.kind)
	}
	if m.createSess.desired == "" || !strings.Contains(m.createSess.desired, "my-bucket") {
		t.Errorf("desired = %q, want the validated JSON", m.createSess.desired)
	}
	if cmd != nil {
		t.Error("valid close should open the confirm overlay, not reissue a command")
	}
}

func TestEditorClosedInvalidReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "Tags: []\n") // missing required BucketName
	defer os.Remove(path)
	cmd := m.handleEditorClosed(editorClosedMsg{path: path})
	if cmd == nil {
		t.Error("invalid close should reopen the editor")
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone while reopening", m.overlay)
	}
	if m.createSess.lastHash == "" {
		t.Error("lastHash not recorded for the no-change guard")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), errBlockStart) {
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
	m.createSess = createSession{
		active:   true,
		typeName: m.aws.typeName,
		scopeKey: m.browseScopeKey(),
		schema:   confirmTestSchema,
		parsed:   confirmTestParsed(),
	}
	if cmd := m.startCreateEditor(); cmd == nil {
		t.Fatal("startCreateEditor should return an editor command")
	}
	path := m.createSess.path
	if path == "" {
		t.Fatal("no temp file written")
	}
	// Close without editing the skeleton.
	cmd := m.handleEditorClosed(editorClosedMsg{path: path})
	if cmd != nil {
		t.Error("an unedited skeleton must cancel on the FIRST close, not reopen")
	}
	if m.createSess.active {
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
	cmd := m.handleEditorClosed(editorClosedMsg{path: path})
	if cmd != nil {
		t.Error("empty document should cancel, not reopen")
	}
	if m.createSess.active {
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
	m.createSess.lastHash = bodyHash(body) // simulate a prior errored reopen, unchanged
	cmd := m.handleEditorClosed(editorClosedMsg{path: path})
	if cmd != nil {
		t.Error("unchanged document after an error should cancel, not loop")
	}
	if m.createSess.active {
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
	cmd := m.handleEditorClosed(editorClosedMsg{path: "/some/other/path"})
	if cmd != nil {
		t.Error("a stale editor close (wrong path) should be a no-op")
	}
	if !m.createSess.active || m.createSess.path != path {
		t.Error("a stale close mutated the active session")
	}
}

// ---- create: confirm actions -----------------------------------------------

func TestCreateConfirmSubmits(t *testing.T) {
	m := browsingWithRows(t)
	m.createSess = createSession{active: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey(), desired: `{"BucketName":"b"}`}
	m.overlay = overlayConfirm
	m.confirm.openCreate(m.aws.typeName, "BucketName: my-bucket\n")
	cmd := m.confirm.update(&m, keyConfirm('y'))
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
	m.createSess.desired = `{"BucketName":"b"}`
	m.overlay = overlayConfirm
	m.confirm.openCreate(m.aws.typeName, "BucketName: my-bucket\n")
	cmd := m.confirm.update(&m, keyConfirm('e'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone while reopening", m.overlay)
	}
	if cmd == nil {
		t.Error("edit-again should reopen the editor")
	}
	if m.createSess.path != path {
		t.Error("edit-again should reuse the same temp file")
	}
}

func TestCreateConfirmCancelRemovesTempFile(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: b\n")
	m.overlay = overlayConfirm
	m.confirm.openCreate(m.aws.typeName, "BucketName: my-bucket\n")
	cmd := m.confirm.update(&m, keyConfirm('n'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone after cancel", m.overlay)
	}
	if m.createSess.active {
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
	next, cmd := m.Update(mutationStartedMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "id", token: "tok",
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
	next, cmd := m.Update(mutationStartedMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "id", token: "",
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
	next, cmd := m.Update(mutationStartedMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "id", token: "tok", sourcePath: path,
	})
	m = next.(model)
	// The session + temp file must survive the async wait so a failure can reopen.
	if !m.createSess.active {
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
	next, _ := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "id", sourcePath: path,
	})
	m = next.(model)
	if m.createSess.active {
		t.Error("a successful create should clear the session")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a successful create should remove the temp file")
	}
}

func TestMutationDoneCreateAcceptsSelectedGroupOrigin(t *testing.T) {
	m, east, west := groupedEditModel(t)
	path := newCreateSess(&m, "BucketName: b\n")
	m.createSess.targetScope = west
	m.createSess.scopeKey = west.cacheKey()

	next, cmd := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: east.cacheKey(), typeName: m.aws.typeName,
		identifier: "wrong", sourcePath: path,
	})
	m = next.(model)
	if cmd != nil || !m.createSess.active {
		t.Fatal("stale create completion from another origin should be dropped")
	}

	next, cmd = m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: west.cacheKey(), typeName: m.aws.typeName,
		identifier: "created", sourcePath: path,
	})
	m = next.(model)
	if m.createSess.active {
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
// waiter (mutationDoneMsg), so the editor must reopen with the failure annotated
// rather than just dropping the user's document.
func TestMutationDoneAsyncCreateFailureReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newCreateSess(&m, "BucketName: dup\n")
	defer os.Remove(path)
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "dup", err: errors.New("waiter state transitioned to Failure"), sourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("an async create failure should reopen the editor")
	}
	if !m.createSess.active {
		t.Error("the create session must stay active for the reopen")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), errBlockStart) || !strings.Contains(string(b), "Failure") {
		t.Errorf("temp file not annotated with the async failure:\n%s", b)
	}
}

func TestMutationDoneSuccessRefreshes(t *testing.T) {
	m := browsingWithRows(t)
	gen := m.gen
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "my-id",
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
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "id", err: errors.New("provisioning failed"),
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
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen - 1, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "id",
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
	next, _ := m.Update(mutationStartErrMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		err: errors.New("access denied"),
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
	next, cmd := m.Update(mutationStartErrMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		err: errors.New("server rejected"), sourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("a create submit error should reopen the editor")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), errBlockStart) || !strings.Contains(string(b), "server rejected") {
		t.Errorf("file not annotated with the submit error:\n%s", b)
	}
}

// TestCreateRebindReachesDispatch proves the '+' create hotkey dispatch consults
// the keymap (key.Matches), not a literal: rebinding create to 'X' makes 'X'
// start the flow and retires '+'. (Create opens the editor, not an overlay, so it
// can't ride TestRebindReachesDispatchAllActions's overlay assertion.)
func TestCreateRebindReachesDispatch(t *testing.T) {
	m := browsingWithRows(t)
	m.keys = defaultKeyMap().withOverrides(map[string][]string{"create": {"X"}})
	if _, handled := m.handleGlobalKeys(keyConfirm('X')); !handled || !m.createSess.active {
		t.Errorf("rebound create key 'X' did not start the flow (handled=%v active=%v)", handled, m.createSess.active)
	}

	m2 := browsingWithRows(t)
	m2.keys = defaultKeyMap().withOverrides(map[string][]string{"create": {"X"}})
	if _, handled := m2.handleGlobalKeys(keyConfirm('+')); handled {
		t.Error("default '+' still triggered create after rebind (dispatch uses a literal, not key.Matches)")
	}
}

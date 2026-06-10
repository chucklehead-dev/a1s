package main

import (
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/props"
)

const editTestSchema = `{
  "properties": {
    "BucketName": {"type": "string"},
    "VersioningStatus": {"type": "string"},
    "Arn": {"type": "string"}
  },
  "createOnlyProperties": ["/properties/BucketName"],
  "readOnlyProperties": ["/properties/Arn"]
}`

const editTestCurrent = `{"BucketName":"b","VersioningStatus":"Suspended","Arn":"arn:x"}`

func editTestParsed() props.CreateSchema {
	cs, _ := props.ParseSchemaForCreate(editTestSchema)
	return cs
}

// newEditSess writes body to a temp file and seeds an active edit session (with
// the edit-test schema + current state) on m, returning the temp path. Mirrors
// newCreateSess.
func newEditSess(m *model, body string) string {
	path, _ := writeEditTempFile(body)
	ref := resourceRef{Scope: m.browseScope(), Identifier: "my-id"}
	m.editSess = editSession{
		active:     true,
		typeName:   m.aws.typeName,
		ref:        ref,
		scopeKey:   ref.Scope.CacheKey(),
		identifier: "my-id",
		path:       path,
		schema:     editTestSchema,
		parsed:     editTestParsed(),
		current:    editTestCurrent,
	}
	return path
}

func groupedEditModel(t *testing.T) (model, browseScope, browseScope) {
	t.Helper()
	m := browsing(t)
	m.providers.detail = func(*awsSession) fetch.DetailGetter { return stubGetter{json: editTestCurrent} }
	m.providers.schema = func(*awsSession) schemaDescriber {
		return &fakeSchemaDescriber{schema: editTestSchema, provisioning: "FULLY_MUTABLE"}
	}
	m.activeGroupScopeID = config.GroupScopeID("both")
	m.activeGroupMembers = []*resourceContextRuntime{
		{
			context: config.RegionScope{ID: "east", Alias: "east-prod", Region: "us-east-1"},
			identity: credentialIdentity{
				AccountID:   "111111111111",
				AccountName: "East",
				RoleName:    "Admin",
			},
		},
		{
			context: config.RegionScope{ID: "west", Alias: "west-prod", Region: "us-west-2"},
			identity: credentialIdentity{
				AccountID:   "222222222222",
				AccountName: "West",
				RoleName:    "ReadOnly",
			},
		},
	}
	east := resourceContextBrowseScope(config.RegionScopeID("east"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.resourceList.reset()
	m.resourceList.cols = []string{"Name"}
	m.resourceList.showGroupOrigins = true
	m.resourceList.ids = []string{"shared-id", "shared-id"}
	m.resourceList.scopes = []browseScope{east, west}
	m.resourceList.listProps = []string{`{"Name":"east"}`, `{"Name":"west"}`}
	m.resourceList.idIndex = map[string]int{"shared-id": 1}
	m.resourceList.refIndex = map[resourceRef]int{
		{Scope: east, Identifier: "shared-id"}: 0,
		{Scope: west, Identifier: "shared-id"}: 1,
	}
	m.resourceList.rows = m.resourceList.buildRows(&m)
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)
	m.resourceList.tbl.SetCursor(1)
	return m, east, west
}

// ---- edit: hotkey + load flow ----------------------------------------------

func TestEditHotkeyOpensFromList(t *testing.T) {
	m := browsingWithRows(t)
	id := m.resourceList.selectedID()
	if id == "" {
		t.Fatal("setup: no selected row")
	}
	cmd, handled := m.handleGlobalKeys(hotkey('e'))
	if !handled {
		t.Fatal("'e' not handled as a global hotkey on the list")
	}
	if !m.editSess.active || !m.editSess.pending {
		t.Errorf("editSess = %+v, want active+pending (awaiting load)", m.editSess)
	}
	if m.editSess.identifier != id {
		t.Errorf("editSess.identifier = %q, want %q", m.editSess.identifier, id)
	}
	if cmd == nil {
		t.Error("expected an edit-load command")
	}
}

func TestEditHotkeyWorksFromDetail(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	cmd, handled := m.handleGlobalKeys(hotkey('e'))
	if !handled {
		t.Fatal("'e' should be handled on the detail view")
	}
	if m.editSess.identifier != "i-0abc123" {
		t.Errorf("editSess.identifier = %q, want the detail resource i-0abc123", m.editSess.identifier)
	}
	if cmd == nil {
		t.Error("expected an edit-load command from detail")
	}
}

func TestEditFromGroupedListUsesSelectedRowOrigin(t *testing.T) {
	m, _, west := groupedEditModel(t)
	cmd := m.openEdit()
	if cmd == nil {
		t.Fatal("expected an edit-load command")
	}
	if got := m.editSess.ref; !got.Matches(resourceRef{Scope: west, Identifier: "shared-id"}) {
		t.Fatalf("editSess.ref = %#v, want west/shared-id", got)
	}
	if got := m.editSess.scopeKey; got != west.CacheKey() {
		t.Fatalf("editSess.scopeKey = %q, want %q", got, west.CacheKey())
	}
	if m.editSess.identifier != "shared-id" {
		t.Fatalf("editSess.identifier = %q, want shared-id", m.editSess.identifier)
	}
}

func TestEditNoOpWhenEmpty(t *testing.T) {
	m := browsing(t)
	m.resourceList.reset()
	m = step(m, resourcesPageMsg{Stamp: m.currentStamp()})
	cmd := m.openEdit()
	if m.editSess.active {
		t.Error("openEdit should be a no-op on an empty list")
	}
	if cmd != nil {
		t.Error("expected no command opening edit on an empty list")
	}
}

func TestEditReadyLaunchesEditor(t *testing.T) {
	m := browsingWithRows(t)
	m.editSess = editSession{active: true, pending: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey(), identifier: "my-id"}
	cmd := m.handleEditReady(editReadyMsg{
		scopeKey: m.browseScopeKey(), typeName: m.aws.typeName, identifier: "my-id",
		current: editTestCurrent, schema: editTestSchema, provisioning: "IMMUTABLE",
	})
	if m.editSess.path == "" {
		t.Fatal("editor temp file not written after edit-ready")
	}
	defer os.Remove(m.editSess.path)
	if m.editSess.pending {
		t.Error("pending should clear once the editor launches")
	}
	if m.editSess.provisioning != "IMMUTABLE" {
		t.Errorf("provisioning not stored: %q", m.editSess.provisioning)
	}
	if cmd == nil {
		t.Error("expected an editor (ExecProcess) command")
	}
	b, _ := os.ReadFile(m.editSess.path)
	// The document holds the current values, with read-only Arn annotated.
	if !strings.Contains(string(b), "VersioningStatus: Suspended") || !strings.Contains(string(b), "read-only") {
		t.Errorf("edit document missing current state / annotations:\n%s", b)
	}
	// Cached the description for reuse.
	if e, ok := m.createSchemaCache[m.schemaKey(m.aws.typeName)]; !ok || e.provisioning != "IMMUTABLE" {
		t.Error("edit-ready should cache the type description (incl. provisioning)")
	}
}

func TestEditReadyErrorCancels(t *testing.T) {
	m := browsingWithRows(t)
	m.editSess = editSession{active: true, pending: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey(), identifier: "my-id"}
	cmd := m.handleEditReady(editReadyMsg{
		scopeKey: m.browseScopeKey(), typeName: m.aws.typeName, identifier: "my-id",
		err: errors.New("AccessDenied"),
	})
	if m.editSess.active {
		t.Error("a load error should cancel the edit session")
	}
	if m.overlay != overlayError || !strings.Contains(m.errorModal.reason, "AccessDenied") {
		t.Fatalf("error modal = %v/%q, want AccessDenied", m.overlay, m.errorModal.reason)
	}
	if !containsErrorField(m.errorModal.fields, "operation", "GetResource") ||
		!containsErrorField(m.errorModal.fields, "identifier", "my-id") {
		t.Errorf("error fields = %#v, want operation and identifier context", m.errorModal.fields)
	}
	if cmd != nil {
		t.Error("a cancelled edit should not return a command")
	}
}

func TestEditReadyStaleDropped(t *testing.T) {
	m := browsingWithRows(t)
	m.editSess = editSession{active: true, pending: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey(), identifier: "my-id"}
	// A result for a different identifier than the live session is dropped.
	cmd := m.handleEditReady(editReadyMsg{
		scopeKey: m.browseScopeKey(), typeName: m.aws.typeName, identifier: "other-id",
		current: editTestCurrent, schema: editTestSchema,
	})
	if cmd != nil || m.editSess.path != "" || m.editSess.identifier != "my-id" {
		t.Error("a stale edit-ready (wrong identifier) should be dropped")
	}
}

// ---- edit: editor-close validation loop ------------------------------------

func TestEditEditorClosedValidOpensConfirm(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "BucketName: b\nVersioningStatus: Enabled\nArn: arn:x\n")
	defer os.Remove(path)
	m.editSess.lastHash = "baseline-differs" // simulate an edit was made
	cmd := m.handleEditEditorClosed(editorClosedMsg{path: path})
	if m.overlay != overlayConfirm || m.confirm.kind != confirmUpdate {
		t.Fatalf("overlay = %v kind = %v, want confirm/update", m.overlay, m.confirm.kind)
	}
	if m.editSess.patch == "" || !strings.Contains(m.editSess.patch, "VersioningStatus") {
		t.Errorf("patch = %q, want a replace of VersioningStatus", m.editSess.patch)
	}
	if cmd != nil {
		t.Error("a valid close should open the confirm overlay, not reissue a command")
	}
}

func TestEditEditorClosedReadOnlyChangeReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "BucketName: b\nVersioningStatus: Suspended\nArn: arn:TAMPERED\n")
	defer os.Remove(path)
	m.editSess.lastHash = "baseline-differs"
	cmd := m.handleEditEditorClosed(editorClosedMsg{path: path})
	if cmd == nil {
		t.Error("changing a read-only property should reopen the editor")
	}
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone while reopening", m.overlay)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), editbuf.ErrBlockStart) || !strings.Contains(string(b), "read-only") {
		t.Errorf("file not annotated with the read-only error:\n%s", b)
	}
}

func TestEditEditorClosedNoChangeCancels(t *testing.T) {
	m := browsingWithRows(t)
	body := "BucketName: b\nVersioningStatus: Suspended\nArn: arn:x\n"
	path := newEditSess(&m, body)
	m.editSess.lastHash = editbuf.BodyHash(body) // closed unchanged since presented
	cmd := m.handleEditEditorClosed(editorClosedMsg{path: path})
	if cmd != nil {
		t.Error("an unchanged edit should cancel, not reopen")
	}
	if m.editSess.active {
		t.Error("editSess should be cleared on cancel")
	}
	if !strings.Contains(m.status, "no changes") {
		t.Errorf("status = %q, want a no-changes notice", m.status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("temp file should be removed on cancel")
	}
}

func TestEditEditorClosedNoOpEditCancels(t *testing.T) {
	m := browsingWithRows(t)
	// Different bytes from lastHash (so the no-change short-circuit doesn't fire),
	// but semantically identical to current → ValidateUpdate returns ErrNoChanges.
	path := newEditSess(&m, "VersioningStatus: Suspended\nBucketName: b\nArn: arn:x\n")
	m.editSess.lastHash = "different-bytes"
	cmd := m.handleEditEditorClosed(editorClosedMsg{path: path})
	if cmd != nil {
		t.Error("a semantically no-op edit should cancel, not submit")
	}
	if m.editSess.active {
		t.Error("editSess should be cleared")
	}
	if !strings.Contains(m.status, "no changes") {
		t.Errorf("status = %q, want a no-changes notice", m.status)
	}
}

func TestEditEditorClosedStaleDropped(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	cmd := m.handleEditEditorClosed(editorClosedMsg{path: "/some/other/path"})
	if cmd != nil {
		t.Error("a stale editor close (wrong path) should be a no-op")
	}
	if !m.editSess.active || m.editSess.path != path {
		t.Error("a stale close mutated the active edit session")
	}
}

// ---- edit: confirm actions + view ------------------------------------------

func seedUpdateConfirm(m *model, immutable bool) {
	m.editSess = editSession{
		active: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey(), identifier: "my-id",
		desired: `{"VersioningStatus":"Enabled"}`, patch: `[{"op":"replace","path":"/VersioningStatus","value":"Enabled"}]`,
		path: "/tmp/a1s-edit-seed.yaml",
	}
	m.overlay = overlayConfirm
	m.confirm.openUpdate(m.aws.typeName, "my-id",
		"VersioningStatus: Suspended\n", "VersioningStatus: Enabled\n", m.editSess.patch, immutable)
}

func TestUpdateConfirmSubmits(t *testing.T) {
	m := browsingWithRows(t)
	seedUpdateConfirm(&m, false)
	cmd := m.confirm.update(&m, hotkey('y'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone after submit", m.overlay)
	}
	if !strings.Contains(m.status, "updating") || !strings.Contains(m.status, "my-id") {
		t.Errorf("status = %q, want an updating notice", m.status)
	}
	if !m.spinnerActive || cmd == nil {
		t.Error("submit should activate the spinner and issue an update command")
	}
}

func TestSubmitUpdateAttributesMutationToEditOrigin(t *testing.T) {
	m, _, west := groupedEditModel(t)
	mut := &fakeResourceMutator{updateToken: "tok-u"}
	m.providers.mutator = func(*awsSession) resourceMutator { return mut }
	path := newEditSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	m.editSess.ref = resourceRef{Scope: west, Identifier: "shared-id"}
	m.editSess.scopeKey = west.CacheKey()
	m.editSess.identifier = "shared-id"
	m.editSess.patch = `[{"op":"replace","path":"/VersioningStatus","value":"Enabled"}]`

	cmd := m.submitUpdate()
	if cmd == nil {
		t.Fatal("expected submitUpdate to issue a command")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("submitUpdate command = %T len=%d, want two-command batch", msg, len(batch))
	}
	updateMsg := batch[1]()
	started, ok := updateMsg.(mutationStartedMsg)
	if !ok {
		t.Fatalf("update command returned %T, want mutationStartedMsg", updateMsg)
	}
	if got := started.scopeKey; got != west.CacheKey() {
		t.Fatalf("mutation scopeKey = %q, want %q", got, west.CacheKey())
	}
	if mut.gotID != "shared-id" || mut.gotPatch != m.editSess.patch {
		t.Fatalf("mutator saw id=%q patch=%q", mut.gotID, mut.gotPatch)
	}
}

func TestUpdateConfirmCancel(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{hotkey('n'), {Code: tea.KeyEscape}} {
		m := browsingWithRows(t)
		seedUpdateConfirm(&m, false)
		cmd := m.confirm.update(&m, k)
		if m.overlay != overlayNone || m.editSess.active {
			t.Errorf("cancel should close the overlay and clear the edit session (overlay=%v active=%v)", m.overlay, m.editSess.active)
		}
		if cmd != nil {
			t.Error("cancel should not issue a command")
		}
	}
}

func TestUpdateConfirmEditAgain(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "BucketName: b\n")
	defer os.Remove(path)
	m.editSess.desired = `{"VersioningStatus":"Enabled"}`
	m.editSess.patch = `[{"op":"replace","path":"/VersioningStatus","value":"Enabled"}]`
	m.overlay = overlayConfirm
	m.confirm.openUpdate(m.aws.typeName, "my-id", "a\n", "b\n", m.editSess.patch, false)
	cmd := m.confirm.update(&m, hotkey('e'))
	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone while reopening", m.overlay)
	}
	if cmd == nil {
		t.Error("edit-again should reopen the editor")
	}
}

func TestUpdateConfirmViewShowsImmutableWarningAndPatch(t *testing.T) {
	m := browsingWithRows(t)
	seedUpdateConfirm(&m, true)
	m.propagateSize()
	got := m.confirm.view(&m)
	if !strings.Contains(got, "IMMUTABLE") {
		t.Errorf("immutable confirm should warn about delete+recreate:\n%s", got)
	}
	// The git-style unified diff shows the removed line ("- …") and the added line
	// ("+ …"); the JSON patch block follows.
	for _, want := range []string{
		"- VersioningStatus: Suspended",
		"+ VersioningStatus: Enabled",
		"JSON Patch", "replace",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("update confirm view missing %q:\n%s", want, got)
		}
	}
}

func TestUpdateConfirmViewNoWarningWhenMutable(t *testing.T) {
	m := browsingWithRows(t)
	seedUpdateConfirm(&m, false)
	m.propagateSize()
	if strings.Contains(m.confirm.view(&m), "IMMUTABLE") {
		t.Error("a mutable update should not show the IMMUTABLE warning")
	}
}

// The update confirm must honour the measured-layout invariant: with a huge
// current/desired state and a huge patch, the diff + patch blocks are budgeted so
// the rendered view never exceeds the body height (h>=12, per the cross-screen
// height-budget property test) or the frame width.
func TestUpdateConfirmViewFitsHeightBudget(t *testing.T) {
	m := browsingWithRows(t)
	big := strings.Repeat("Key: a-fairly-long-value-to-force-truncation-of-the-line\n", 200)
	patch := "[" + strings.Repeat(`{"op":"replace","path":"/Prop","value":"x"},`, 200) + `{"op":"add","path":"/z","value":1}]`
	// Narrow widths included so the IMMUTABLE warning (a long fixed string) is
	// width-clamped rather than wrapping into an uncounted extra row.
	sizes := []struct{ w, h int }{
		{100, 30}, {100, 14}, {100, 12}, {40, 24}, {50, 12},
	}
	for _, s := range sizes {
		m.confirm.setSize(s.w, s.h)
		m.confirm.openUpdate("AWS::S3::Bucket", "an-identifier-that-is-also-fairly-long", big, big, patch, true)
		got := m.confirm.view(&m)
		if gh := lipgloss.Height(got); gh > s.h {
			t.Errorf("w=%d h=%d: update confirm view height %d exceeds budget", s.w, s.h, gh)
		}
		if gw := lipgloss.Width(got); gw > s.w {
			t.Errorf("w=%d h=%d: update confirm view width %d exceeds %d", s.w, s.h, gw, s.w)
		}
	}
}

// ---- edit: mutation result handlers ----------------------------------------

func TestUpdateMutationDoneSuccessRefreshesList(t *testing.T) {
	m := browsingWithRows(t)
	gen := m.gen
	path := newEditSess(&m, "BucketName: b\n")
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationUpdate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "my-id", sourcePath: path,
	})
	m = next.(model)
	if m.editSess.active {
		t.Error("a successful update should clear the edit session")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a successful update should remove the temp file")
	}
	if !strings.Contains(m.status, "updated my-id") {
		t.Errorf("status = %q, want 'updated my-id'", m.status)
	}
	if m.gen != gen+1 || cmd == nil {
		t.Error("update success on the list should re-page (bump gen + command)")
	}
}

func TestUpdateMutationDoneSuccessRefreshesDetailInPlace(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	gen := m.gen
	path := newEditSess(&m, "x: 1\n")
	m.editSess.identifier = "i-0abc123"
	m.editSess.ref = resourceRef{Scope: m.browseScope(), Identifier: "i-0abc123"}
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationUpdate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "i-0abc123", sourcePath: path,
	})
	m = next.(model)
	if m.state != screenResourceDetail {
		t.Errorf("state = %v, want to stay on detail after an in-place update", m.state)
	}
	if m.gen != gen {
		t.Errorf("an in-place detail refresh must NOT bump gen (got %d want %d)", m.gen, gen)
	}
	if cmd == nil {
		t.Error("expected a detail-refresh command")
	}
}

func TestUpdateMutationDoneInvalidatesEditedOriginOnly(t *testing.T) {
	m, east, west := groupedEditModel(t)
	path := newEditSess(&m, "x: 1\n")
	m.editSess.identifier = "shared-id"
	m.editSess.ref = resourceRef{Scope: west, Identifier: "shared-id"}
	m.editSess.scopeKey = west.CacheKey()
	m.fetch.Store(east.CacheKey(), m.aws.typeName, "shared-id", `{"Arn":"arn:east"}`)
	m.fetch.Store(west.CacheKey(), m.aws.typeName, "shared-id", `{"Arn":"arn:west"}`)

	next, cmd := m.Update(mutationDoneMsg{
		op: mutationUpdate, gen: m.gen, scopeKey: west.CacheKey(), typeName: m.aws.typeName,
		identifier: "shared-id", sourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Fatal("expected a reload command after update success")
	}
	if _, ok := m.fetch.Cached(west.CacheKey(), m.aws.typeName, "shared-id"); ok {
		t.Fatal("west origin detail cache was not invalidated")
	}
	if got, ok := m.fetch.Cached(east.CacheKey(), m.aws.typeName, "shared-id"); !ok || !strings.Contains(got, "arn:east") {
		t.Fatalf("east origin cache = %q ok=%v, want untouched east detail", got, ok)
	}
}

func TestUpdateMutationDoneAsyncFailureReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "VersioningStatus: Enabled\nBucketName: b\nArn: arn:x\n")
	defer os.Remove(path)
	next, cmd := m.Update(mutationDoneMsg{
		op: mutationUpdate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "my-id", err: errors.New("update transitioned to Failure"), sourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("an async update failure should reopen the editor")
	}
	if !m.editSess.active {
		t.Error("the edit session must stay active for the reopen")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), editbuf.ErrBlockStart) || !strings.Contains(string(b), "Failure") {
		t.Errorf("temp file not annotated with the async failure:\n%s", b)
	}
}

func TestUpdateMutationStartErrReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "VersioningStatus: Enabled\nBucketName: b\nArn: arn:x\n")
	defer os.Remove(path)
	next, cmd := m.Update(mutationStartErrMsg{
		op: mutationUpdate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		err: errors.New("ValidationException"), sourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("an update submit error should reopen the editor")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), editbuf.ErrBlockStart) || !strings.Contains(string(b), "ValidationException") {
		t.Errorf("file not annotated with the submit error:\n%s", b)
	}
}

// A completing create/delete must NOT silently destroy an unrelated in-flight edit
// session (its temp file + reviewed document): reloadResourceList — the
// create/delete success refresh path — leaves editSess alone.
func TestCreateCompletionPreservesActiveEdit(t *testing.T) {
	m := browsingWithRows(t)
	editPath := newEditSess(&m, "BucketName: b\n")
	defer os.Remove(editPath)
	m.editSess.desired = `{"X":"y"}`
	m.editSess.patch = `[{"op":"replace","path":"/X","value":"y"}]`
	next, _ := m.Update(mutationDoneMsg{
		op: mutationCreate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "new-res",
	})
	m = next.(model)
	if !m.editSess.active || m.editSess.patch == "" {
		t.Error("a completing create must not destroy an unrelated in-flight edit session")
	}
	if _, err := os.Stat(editPath); err != nil {
		t.Error("the edit's temp file must survive a create completion")
	}
}

// A no-token update from the detail view must refresh in place (afterUpdate), not
// re-page the list, and must clean up its edit session.
func TestUpdateMutationStartedNoTokenFromDetailRefreshesInPlace(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceDetail
	m.browse.Detail.Reset("i-0abc123")
	gen := m.gen
	path := newEditSess(&m, "x: 1\n")
	m.editSess.identifier = "i-0abc123"
	next, cmd := m.Update(mutationStartedMsg{
		op: mutationUpdate, gen: m.gen, scopeKey: m.browseScopeKey(), typeName: m.aws.typeName,
		identifier: "i-0abc123", token: "", sourcePath: path,
	})
	m = next.(model)
	if m.state != screenResourceDetail || m.gen != gen {
		t.Errorf("a no-token update from detail should refresh in place (state=%v gen=%d want %d)", m.state, m.gen, gen)
	}
	if m.editSess.active {
		t.Error("a no-token update should clear the edit session")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a no-token update should remove the temp file")
	}
	if cmd == nil {
		t.Error("expected a refresh command")
	}
}

// TestEditRebindReachesDispatch proves the 'e' edit hotkey dispatch consults the
// keymap (key.Matches), not a literal: rebinding edit to 'X' makes 'X' start the
// flow and retires 'e'. (Edit loads asynchronously, not an overlay, so it can't
// ride TestRebindReachesDispatchAllActions's overlay assertion.)
func TestEditRebindReachesDispatch(t *testing.T) {
	m := browsingWithRows(t)
	m.keys = appkeys.Default().WithOverrides(map[string][]string{"edit": {"X"}})
	if _, handled := m.handleGlobalKeys(hotkey('X')); !handled || !m.editSess.active {
		t.Errorf("rebound edit key 'X' did not start the flow (handled=%v active=%v)", handled, m.editSess.active)
	}

	m2 := browsingWithRows(t)
	m2.keys = appkeys.Default().WithOverrides(map[string][]string{"edit": {"X"}})
	if _, handled := m2.handleGlobalKeys(hotkey('e')); handled {
		t.Error("default 'e' still triggered edit after rebind (dispatch uses a literal, not key.Matches)")
	}
}

// ---- create: NON_PROVISIONABLE gate ----------------------------------------

func TestCreateBlockedNonProvisionableCached(t *testing.T) {
	m := browsingWithRows(t)
	m.createSchemaCache[m.schemaKey(m.aws.typeName)] = createSchemaEntry{
		raw: editTestSchema, parsed: editTestParsed(), provisioning: "NON_PROVISIONABLE",
	}
	cmd := m.openCreate()
	if cmd != nil {
		t.Error("create on a NON_PROVISIONABLE type must not open the editor")
	}
	if m.createSess.active {
		t.Error("create session should be cancelled for a NON_PROVISIONABLE type")
	}
	if !strings.Contains(m.status, "not provisionable") {
		t.Errorf("status = %q, want a not-provisionable notice", m.status)
	}
}

func TestCreateBlockedNonProvisionableOnSchemaLoad(t *testing.T) {
	m := browsingWithRows(t)
	m.createSess = createSession{active: true, pending: true, typeName: m.aws.typeName, scopeKey: m.browseScopeKey()}
	next, cmd := m.Update(createSchemaLoadedMsg{
		scopeKey: m.browseScopeKey(), typeName: m.aws.typeName, schema: editTestSchema, provisioning: "NON_PROVISIONABLE",
	})
	m = next.(model)
	if cmd != nil {
		t.Error("a NON_PROVISIONABLE schema load must not launch the editor")
	}
	if m.createSess.active || m.createSess.path != "" {
		t.Error("the pending create should be cancelled for a NON_PROVISIONABLE type")
	}
	if !strings.Contains(m.status, "not provisionable") {
		t.Errorf("status = %q, want a not-provisionable notice", m.status)
	}
}

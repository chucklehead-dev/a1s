package main

import (
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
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
	path, _ := editbuf.WriteTempFile("edit", body)
	ref := resourceRef{Scope: m.browseScope(), Identifier: "my-id"}
	m.mutate.EditSess = mutate.EditSession{
		Active:     true,
		TypeName:   m.aws.typeName,
		Ref:        ref,
		ScopeKey:   ref.Scope.CacheKey(),
		Identifier: "my-id",
		Path:       path,
		Schema:     editTestSchema,
		Parsed:     editTestParsed(),
		Current:    editTestCurrent,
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
	// Production group activation clears the region scope (prepareTargetRuntime);
	// mirror that invariant so browseScope() resolves to the group.
	m.browseRegionScopeID = ""
	m.activeGroupMembers = []*contexts.RegionRuntime{
		{
			Context: config.RegionScope{ID: "east", Alias: "east-prod", Region: "us-east-1"},
			Identity: contexts.CredentialIdentity{
				AccountID:   "111111111111",
				AccountName: "East",
				RoleName:    "Admin",
			},
		},
		{
			Context: config.RegionScope{ID: "west", Alias: "west-prod", Region: "us-west-2"},
			Identity: contexts.CredentialIdentity{
				AccountID:   "222222222222",
				AccountName: "West",
				RoleName:    "ReadOnly",
			},
		},
	}
	east := resourceContextBrowseScope(config.RegionScopeID("east"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.browse.List.Reset()
	m.browse.List.Cols = []string{"Name"}
	m.browse.List.ShowGroupOrigins = true
	m.browse.List.IDs = []string{"shared-id", "shared-id"}
	m.browse.List.Scopes = []browseScope{east, west}
	m.browse.List.ListProps = []string{`{"Name":"east"}`, `{"Name":"west"}`}
	m.browse.List.IDIndex = map[string]int{"shared-id": 1}
	m.browse.List.RefIndex = map[resourceRef]int{
		{Scope: east, Identifier: "shared-id"}: 0,
		{Scope: west, Identifier: "shared-id"}: 1,
	}
	m.browse.List.RebuildAllRows(&m)
	m.browse.List.Tbl.SetCursor(1)
	return m, east, west
}

// ---- edit: hotkey + load flow ----------------------------------------------

func TestEditHotkeyOpensFromList(t *testing.T) {
	m := browsingWithRows(t)
	id := m.browse.List.SelectedID()
	if id == "" {
		t.Fatal("setup: no selected row")
	}
	cmd, handled := m.handleGlobalKeys(hotkey('e'))
	if !handled {
		t.Fatal("'e' not handled as a global hotkey on the list")
	}
	if !m.mutate.EditSess.Active || !m.mutate.EditSess.Pending {
		t.Errorf("editSess = %+v, want active+pending (awaiting load)", m.mutate.EditSess)
	}
	if m.mutate.EditSess.Identifier != id {
		t.Errorf("editSess.identifier = %q, want %q", m.mutate.EditSess.Identifier, id)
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
	if m.mutate.EditSess.Identifier != "i-0abc123" {
		t.Errorf("editSess.identifier = %q, want the detail resource i-0abc123", m.mutate.EditSess.Identifier)
	}
	if cmd == nil {
		t.Error("expected an edit-load command from detail")
	}
}

func TestEditFromGroupedListUsesSelectedRowOrigin(t *testing.T) {
	m, _, west := groupedEditModel(t)
	cmd := m.mutate.OpenEdit(&m)
	if cmd == nil {
		t.Fatal("expected an edit-load command")
	}
	if got := m.mutate.EditSess.Ref; !got.Matches(resourceRef{Scope: west, Identifier: "shared-id"}) {
		t.Fatalf("editSess.ref = %#v, want west/shared-id", got)
	}
	if got := m.mutate.EditSess.ScopeKey; got != west.CacheKey() {
		t.Fatalf("editSess.scopeKey = %q, want %q", got, west.CacheKey())
	}
	if m.mutate.EditSess.Identifier != "shared-id" {
		t.Fatalf("editSess.identifier = %q, want shared-id", m.mutate.EditSess.Identifier)
	}
}

func TestEditNoOpWhenEmpty(t *testing.T) {
	m := browsing(t)
	m.browse.List.Reset()
	m = step(m, browse.PageMsg{Stamp: m.currentStamp()})
	cmd := m.mutate.OpenEdit(&m)
	if m.mutate.EditSess.Active {
		t.Error("openEdit should be a no-op on an empty list")
	}
	if cmd != nil {
		t.Error("expected no command opening edit on an empty list")
	}
}

func TestEditReadyLaunchesEditor(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.EditSess = mutate.EditSession{Active: true, Pending: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey(), Identifier: "my-id"}
	cmd := m.mutate.HandleEditReady(&m, mutate.EditReadyMsg{
		ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName, Identifier: "my-id",
		Current: editTestCurrent, Schema: editTestSchema, Provisioning: "IMMUTABLE",
	})
	if m.mutate.EditSess.Path == "" {
		t.Fatal("editor temp file not written after edit-ready")
	}
	defer os.Remove(m.mutate.EditSess.Path)
	if m.mutate.EditSess.Pending {
		t.Error("pending should clear once the editor launches")
	}
	if m.mutate.EditSess.Provisioning != "IMMUTABLE" {
		t.Errorf("provisioning not stored: %q", m.mutate.EditSess.Provisioning)
	}
	if cmd == nil {
		t.Error("expected an editor (ExecProcess) command")
	}
	b, _ := os.ReadFile(m.mutate.EditSess.Path)
	// The document holds the current values, with read-only Arn annotated.
	if !strings.Contains(string(b), "VersioningStatus: Suspended") || !strings.Contains(string(b), "read-only") {
		t.Errorf("edit document missing current state / annotations:\n%s", b)
	}
	// Cached the description for reuse.
	if e, ok := m.mutate.Session.SchemaCache[m.schemaKey(m.aws.typeName)]; !ok || e.Provisioning != "IMMUTABLE" {
		t.Error("edit-ready should cache the type description (incl. provisioning)")
	}
}

func TestEditReadyErrorCancels(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.EditSess = mutate.EditSession{Active: true, Pending: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey(), Identifier: "my-id"}
	cmd := m.mutate.HandleEditReady(&m, mutate.EditReadyMsg{
		ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName, Identifier: "my-id",
		Err: errors.New("AccessDenied"),
	})
	if m.mutate.EditSess.Active {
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
	m.mutate.EditSess = mutate.EditSession{Active: true, Pending: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey(), Identifier: "my-id"}
	// A result for a different identifier than the live session is dropped.
	cmd := m.mutate.HandleEditReady(&m, mutate.EditReadyMsg{
		ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName, Identifier: "other-id",
		Current: editTestCurrent, Schema: editTestSchema,
	})
	if cmd != nil || m.mutate.EditSess.Path != "" || m.mutate.EditSess.Identifier != "my-id" {
		t.Error("a stale edit-ready (wrong identifier) should be dropped")
	}
}

// ---- edit: editor-close validation loop ------------------------------------

func TestEditEditorClosedValidOpensConfirm(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "BucketName: b\nVersioningStatus: Enabled\nArn: arn:x\n")
	defer os.Remove(path)
	m.mutate.EditSess.LastHash = "baseline-differs" // simulate an edit was made
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if m.overlay != overlayConfirm || m.mutate.Confirm.Kind != mutate.ConfirmUpdate {
		t.Fatalf("overlay = %v kind = %v, want confirm/update", m.overlay, m.mutate.Confirm.Kind)
	}
	if m.mutate.EditSess.Patch == "" || !strings.Contains(m.mutate.EditSess.Patch, "VersioningStatus") {
		t.Errorf("patch = %q, want a replace of VersioningStatus", m.mutate.EditSess.Patch)
	}
	if cmd != nil {
		t.Error("a valid close should open the confirm overlay, not reissue a command")
	}
}

func TestEditEditorClosedReadOnlyChangeReopens(t *testing.T) {
	m := browsingWithRows(t)
	path := newEditSess(&m, "BucketName: b\nVersioningStatus: Suspended\nArn: arn:TAMPERED\n")
	defer os.Remove(path)
	m.mutate.EditSess.LastHash = "baseline-differs"
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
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
	m.mutate.EditSess.LastHash = editbuf.BodyHash(body) // closed unchanged since presented
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Error("an unchanged edit should cancel, not reopen")
	}
	if m.mutate.EditSess.Active {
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
	m.mutate.EditSess.LastHash = "different-bytes"
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Error("a semantically no-op edit should cancel, not submit")
	}
	if m.mutate.EditSess.Active {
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
	cmd := m.mutate.HandleEditorClosed(&m, mutate.EditorClosedMsg{Path: "/some/other/path"})
	if cmd != nil {
		t.Error("a stale editor close (wrong path) should be a no-op")
	}
	if !m.mutate.EditSess.Active || m.mutate.EditSess.Path != path {
		t.Error("a stale close mutated the active edit session")
	}
}

// ---- edit: confirm actions + view ------------------------------------------

func seedUpdateConfirm(m *model, immutable bool) {
	m.mutate.EditSess = mutate.EditSession{
		Active: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey(), Identifier: "my-id",
		Desired: `{"VersioningStatus":"Enabled"}`, Patch: `[{"op":"replace","path":"/VersioningStatus","value":"Enabled"}]`,
		Path: "/tmp/a1s-edit-seed.yaml",
	}
	m.overlay = overlayConfirm
	m.mutate.Confirm.OpenUpdate(m.aws.typeName, "my-id",
		"VersioningStatus: Suspended\n", "VersioningStatus: Enabled\n", m.mutate.EditSess.Patch, immutable)
}

func TestUpdateConfirmSubmits(t *testing.T) {
	m := browsingWithRows(t)
	seedUpdateConfirm(&m, false)
	cmd := confirmAdapter{&m}.update(&m, hotkey('y'))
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
	m.mutate.EditSess.Ref = resourceRef{Scope: west, Identifier: "shared-id"}
	m.mutate.EditSess.ScopeKey = west.CacheKey()
	m.mutate.EditSess.Identifier = "shared-id"
	m.mutate.EditSess.Patch = `[{"op":"replace","path":"/VersioningStatus","value":"Enabled"}]`

	cmd := m.mutate.SubmitUpdate(&m)
	if cmd == nil {
		t.Fatal("expected submitUpdate to issue a command")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("submitUpdate command = %T len=%d, want two-command batch", msg, len(batch))
	}
	updateMsg := batch[1]()
	started, ok := updateMsg.(mutate.MutationStartedMsg)
	if !ok {
		t.Fatalf("update command returned %T, want mutate.MutationStartedMsg", updateMsg)
	}
	if got := started.ScopeKey; got != west.CacheKey() {
		t.Fatalf("mutation scopeKey = %q, want %q", got, west.CacheKey())
	}
	if mut.gotID != "shared-id" || mut.gotPatch != m.mutate.EditSess.Patch {
		t.Fatalf("mutator saw id=%q patch=%q", mut.gotID, mut.gotPatch)
	}
}

func TestUpdateConfirmCancel(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{hotkey('n'), {Code: tea.KeyEscape}} {
		m := browsingWithRows(t)
		seedUpdateConfirm(&m, false)
		cmd := confirmAdapter{&m}.update(&m, k)
		if m.overlay != overlayNone || m.mutate.EditSess.Active {
			t.Errorf("cancel should close the overlay and clear the edit session (overlay=%v active=%v)", m.overlay, m.mutate.EditSess.Active)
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
	m.mutate.EditSess.Desired = `{"VersioningStatus":"Enabled"}`
	m.mutate.EditSess.Patch = `[{"op":"replace","path":"/VersioningStatus","value":"Enabled"}]`
	m.overlay = overlayConfirm
	m.mutate.Confirm.OpenUpdate(m.aws.typeName, "my-id", "a\n", "b\n", m.mutate.EditSess.Patch, false)
	cmd := confirmAdapter{&m}.update(&m, hotkey('e'))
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
	got := m.mutate.Confirm.View(&m)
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
	if strings.Contains(m.mutate.Confirm.View(&m), "IMMUTABLE") {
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
		m.mutate.Confirm.SetSize(s.w, s.h)
		m.mutate.Confirm.OpenUpdate("AWS::S3::Bucket", "an-identifier-that-is-also-fairly-long", big, big, patch, true)
		got := m.mutate.Confirm.View(&m)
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
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationUpdate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "my-id", SourcePath: path,
	})
	m = next.(model)
	if m.mutate.EditSess.Active {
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
	m.mutate.EditSess.Identifier = "i-0abc123"
	m.mutate.EditSess.Ref = resourceRef{Scope: m.browseScope(), Identifier: "i-0abc123"}
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationUpdate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "i-0abc123", SourcePath: path,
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
	m.mutate.EditSess.Identifier = "shared-id"
	m.mutate.EditSess.Ref = resourceRef{Scope: west, Identifier: "shared-id"}
	m.mutate.EditSess.ScopeKey = west.CacheKey()
	m.fetch.Store(east.CacheKey(), m.aws.typeName, "shared-id", `{"Arn":"arn:east"}`)
	m.fetch.Store(west.CacheKey(), m.aws.typeName, "shared-id", `{"Arn":"arn:west"}`)

	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationUpdate, Gen: m.gen, ScopeKey: west.CacheKey(), TypeName: m.aws.typeName,
		Identifier: "shared-id", SourcePath: path,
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
	next, cmd := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationUpdate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "my-id", Err: errors.New("update transitioned to Failure"), SourcePath: path,
	})
	m = next.(model)
	if cmd == nil {
		t.Error("an async update failure should reopen the editor")
	}
	if !m.mutate.EditSess.Active {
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
	next, cmd := m.Update(mutate.MutationStartErrMsg{
		Op: mutate.MutationUpdate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Err: errors.New("ValidationException"), SourcePath: path,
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
	m.mutate.EditSess.Desired = `{"X":"y"}`
	m.mutate.EditSess.Patch = `[{"op":"replace","path":"/X","value":"y"}]`
	next, _ := m.Update(mutate.MutationDoneMsg{
		Op: mutate.MutationCreate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "new-res",
	})
	m = next.(model)
	if !m.mutate.EditSess.Active || m.mutate.EditSess.Patch == "" {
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
	m.mutate.EditSess.Identifier = "i-0abc123"
	next, cmd := m.Update(mutate.MutationStartedMsg{
		Op: mutate.MutationUpdate, Gen: m.gen, ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName,
		Identifier: "i-0abc123", Token: "", SourcePath: path,
	})
	m = next.(model)
	if m.state != screenResourceDetail || m.gen != gen {
		t.Errorf("a no-token update from detail should refresh in place (state=%v gen=%d want %d)", m.state, m.gen, gen)
	}
	if m.mutate.EditSess.Active {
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
	m.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"edit": {"X"}})
	if _, handled := m.handleGlobalKeys(hotkey('X')); !handled || !m.mutate.EditSess.Active {
		t.Errorf("rebound edit key 'X' did not start the flow (handled=%v active=%v)", handled, m.mutate.EditSess.Active)
	}

	m2 := browsingWithRows(t)
	m2.browse.Session.Keys = appkeys.Default().WithOverrides(map[string][]string{"edit": {"X"}})
	if _, handled := m2.handleGlobalKeys(hotkey('e')); handled {
		t.Error("default 'e' still triggered edit after rebind (dispatch uses a literal, not key.Matches)")
	}
}

// ---- create: NON_PROVISIONABLE gate ----------------------------------------

func TestCreateBlockedNonProvisionableCached(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.Session.SchemaCache[m.schemaKey(m.aws.typeName)] = mutate.SchemaEntry{
		Raw: editTestSchema, Parsed: editTestParsed(), Provisioning: "NON_PROVISIONABLE",
	}
	cmd := m.mutate.OpenCreate(&m)
	if cmd != nil {
		t.Error("create on a NON_PROVISIONABLE type must not open the editor")
	}
	if m.mutate.CreateSess.Active {
		t.Error("create session should be cancelled for a NON_PROVISIONABLE type")
	}
	if !strings.Contains(m.status, "not provisionable") {
		t.Errorf("status = %q, want a not-provisionable notice", m.status)
	}
}

func TestCreateBlockedNonProvisionableOnSchemaLoad(t *testing.T) {
	m := browsingWithRows(t)
	m.mutate.CreateSess = mutate.CreateSession{Active: true, Pending: true, TypeName: m.aws.typeName, ScopeKey: m.browseScopeKey()}
	next, cmd := m.Update(mutate.CreateSchemaLoadedMsg{
		ScopeKey: m.browseScopeKey(), TypeName: m.aws.typeName, Schema: editTestSchema, Provisioning: "NON_PROVISIONABLE",
	})
	m = next.(model)
	if cmd != nil {
		t.Error("a NON_PROVISIONABLE schema load must not launch the editor")
	}
	if m.mutate.CreateSess.Active || m.mutate.CreateSess.Path != "" {
		t.Error("the pending create should be cancelled for a NON_PROVISIONABLE type")
	}
	if !strings.Contains(m.status, "not provisionable") {
		t.Errorf("status = %q, want a not-provisionable notice", m.status)
	}
}

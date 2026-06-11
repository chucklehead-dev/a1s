package mutate

// Package-boundary tests for the bulk tag editor, driven through the
// fakeHost seam: target resolution, the form's two-stage flow with its
// cancel paths, the per-origin routing of the launched batch, the no-op
// (already tagged) row path, the tag-flavored failure overlay, and the
// per-target command's fetch→patch→update chain. Root-model dispatch and
// golden coverage stay in cmd/a1s.

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

func typeText(c *Component, h Host, text string) {
	for _, r := range text {
		_ = c.UpdateTagEditor(h, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// taggableHost is a fakeHost parked on a list with two rows from different
// member region scopes, both marked.
func taggableHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost()
	h.surface = BodyList
	h.snap.Scope = browse.GroupScope("g1")
	list := &h.browseComp.List
	list.SetSize(120, 30)
	list.Cols = []string{"Name"}
	list.IDs = []string{"id-a", "id-b"}
	list.Scopes = []browse.Scope{
		browse.RegionScope(config.RegionScopeID("rs-0")),
		browse.RegionScope(config.RegionScopeID("rs-1")),
	}
	list.ListProps = []string{`{"Name":"a"}`, `{"Name":"b"}`}
	list.RebuildAllRows(h)
	for i := range list.IDs {
		list.Tbl.SetCursor(i)
		list.ToggleCurrentMark(h)
	}
	return h
}

func TestSelectedTagTargetsMarkedRowsElseCursorListOnly(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})

	targets := c.SelectedTagTargets(h)
	if len(targets) != 2 || targets[0].Ref.Identifier != "id-a" || targets[1].Ref.Identifier != "id-b" {
		t.Fatalf("marked targets = %+v, want both rows in row order", targets)
	}
	for i, scope := range []string{"rs-0", "rs-1"} {
		if targets[i].Ref.Scope != browse.RegionScope(config.RegionScopeID(scope)) {
			t.Errorf("target %d scope = %v, want its row origin %s", i, targets[i].Ref.Scope, scope)
		}
	}

	h.browseComp.List.ClearMarks(h)
	h.browseComp.List.Tbl.SetCursor(1)
	targets = c.SelectedTagTargets(h)
	if len(targets) != 1 || targets[0].Ref.Identifier != "id-b" {
		t.Fatalf("unmarked targets = %+v, want the cursor row", targets)
	}

	h.surface = BodyDetail
	if targets := c.SelectedTagTargets(h); targets != nil {
		t.Fatalf("detail surface targets = %+v, want none (list-only)", targets)
	}
}

func TestOpenTagEditorOpensFormOverTargets(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})

	_ = c.OpenTagEditor(h)

	if !h.openedOverlay(OverlayTagEditor) {
		t.Fatal("tag editor overlay should open")
	}
	if len(c.TagEditor.Targets) != 2 {
		t.Fatalf("editor targets = %d, want 2", len(c.TagEditor.Targets))
	}
	if c.TagEditor.Remove {
		t.Error("operation should reset to set")
	}
	if !c.TagEditor.TextEntryFocused() {
		t.Error("the key field should be focused for immediate typing")
	}
}

func TestOpenTagEditorNoTargetsNoOp(t *testing.T) {
	h := newFakeHost()
	h.surface = BodyList
	c := New(Options{})

	if cmd := c.OpenTagEditor(h); cmd != nil {
		t.Error("no targets should be a no-op")
	}
	if len(h.opened) != 0 {
		t.Errorf("no overlay should open, got %v", h.opened)
	}
}

func TestTagEditorSubmitArmsConfirmingTagBatch(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{Delete: config.DeleteConfig{ParallelChunkSize: 2}})
	_ = c.OpenTagEditor(h)

	typeText(&c, h, "Team")
	_ = c.UpdateTagEditor(h, tabKey())
	typeText(&c, h, "blue")
	_ = c.UpdateTagEditor(h, enterKey())

	if !h.openedOverlay(OverlayConfirm) {
		t.Fatal("confirm overlay should open on enter")
	}
	if c.DeleteBatch.Status != DeleteBatchConfirming || c.DeleteBatch.Op != BatchTag {
		t.Fatalf("batch = %+v, want a confirming tag batch", c.DeleteBatch)
	}
	if got := c.DeleteBatch.Tag; got != (TagSpec{Key: "Team", Value: "blue"}) {
		t.Fatalf("batch spec = %+v, want set Team=blue", got)
	}
	if c.Confirm.Kind != ConfirmTags || len(c.Confirm.DeleteRows) != 2 {
		t.Fatalf("confirm = kind %d rows %d, want tags kind over 2 rows", c.Confirm.Kind, len(c.Confirm.DeleteRows))
	}
}

func TestTagEditorRemoveSkipsValueAndArmsRemoveSpec(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})
	_ = c.OpenTagEditor(h)

	typeText(&c, h, "Team")
	_ = c.UpdateTagEditor(h, tabKey()) // value
	_ = c.UpdateTagEditor(h, tabKey()) // operation selector
	if c.TagEditor.TextEntryFocused() {
		t.Fatal("operation selector should not capture text entry")
	}
	_ = c.UpdateTagEditor(h, exportSpaceKey()) // toggle to remove
	if !c.TagEditor.Remove {
		t.Fatal("space on the operation selector should toggle to remove")
	}
	if view := c.TagEditor.View(h); strings.Contains(view, "Value") {
		t.Errorf("remove view should hide the value field:\n%s", view)
	}

	_ = c.UpdateTagEditor(h, enterKey())
	if got := c.DeleteBatch.Tag; got != (TagSpec{Remove: true, Key: "Team"}) {
		t.Fatalf("batch spec = %+v, want remove Team", got)
	}
}

func TestTagEditorEnterRequiresKey(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})
	_ = c.OpenTagEditor(h)

	_ = c.UpdateTagEditor(h, enterKey())

	if h.openedOverlay(OverlayConfirm) {
		t.Fatal("confirm must not open without a tag key")
	}
	if c.DeleteBatch.Status != DeleteBatchNone {
		t.Fatalf("batch status = %d, want none", c.DeleteBatch.Status)
	}
	if !strings.Contains(h.lastStatus(), "tag key is required") {
		t.Errorf("status = %q, want the key-required warning", h.lastStatus())
	}
}

func TestTagEditorEscCancelsStageOne(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})
	_ = c.OpenTagEditor(h)

	_ = c.UpdateTagEditor(h, escKey())

	if h.closed != 1 {
		t.Fatalf("closed = %d, want the overlay closed", h.closed)
	}
	if c.DeleteBatch.Status != DeleteBatchNone {
		t.Fatalf("batch status = %d, want none armed", c.DeleteBatch.Status)
	}
	if h.lastStatus() != "tag edit cancelled" {
		t.Errorf("status = %q, want the cancel notice", h.lastStatus())
	}
}

func TestCancelTagConfirmationCancelsStageTwo(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})
	_ = c.BeginTagConfirmation(h, TagSpec{Key: "Team", Value: "blue"}, c.SelectedTagTargets(h))

	c.CancelTagConfirmation(h)

	if c.DeleteBatch.Status != DeleteBatchNone {
		t.Fatalf("batch status = %d, want reset", c.DeleteBatch.Status)
	}
	if h.goBacks != 1 {
		t.Errorf("goBacks = %d, want 1", h.goBacks)
	}
	if h.lastStatus() != "tag edit cancelled" {
		t.Errorf("status = %q, want the cancel notice", h.lastStatus())
	}
}

func TestSubmitTagBatchRoutesEachTargetThroughItsOrigin(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{Delete: config.DeleteConfig{ParallelChunkSize: 4}})
	_ = c.BeginTagConfirmation(h, TagSpec{Key: "Team", Value: "blue"}, c.SelectedTagTargets(h))

	_ = c.SubmitTagBatch(h)

	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Fatalf("batch status = %d, want running", c.DeleteBatch.Status)
	}
	if len(c.DeleteBatch.InFlight) != 2 {
		t.Fatalf("in-flight = %d, want both targets", len(c.DeleteBatch.InFlight))
	}
	want := []browse.Scope{
		browse.RegionScope(config.RegionScopeID("rs-0")),
		browse.RegionScope(config.RegionScopeID("rs-1")),
	}
	for name, got := range map[string][]browse.Scope{"mutator": h.mutatorScopes, "getter": h.getterScopes} {
		if len(got) != len(want) {
			t.Fatalf("%s resolved %d scopes, want %d", name, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s scope %d = %v, want the row origin %v", name, i, got[i], want[i])
			}
		}
	}
	if !strings.Contains(h.lastStatus(), "tagging 2 resource(s)") {
		t.Errorf("status = %q, want tag batch progress", h.lastStatus())
	}
}

func TestSubmitGuardsRequireMatchingBatchOp(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})
	_ = c.BeginTagConfirmation(h, TagSpec{Key: "Team"}, c.SelectedTagTargets(h))

	if cmd := c.SubmitDeleteBatch(h); cmd != nil {
		t.Error("the delete submit must not start a tag batch")
	}
	if c.DeleteBatch.Status != DeleteBatchConfirming {
		t.Fatalf("batch status = %d, want still confirming", c.DeleteBatch.Status)
	}

	_ = c.BeginDeleteConfirmation(h, c.SelectedTagTargets(h))
	if cmd := c.SubmitTagBatch(h); cmd != nil {
		t.Error("the tag submit must not start a delete batch")
	}
}

// runningTagBatch arms and submits a two-target tag batch.
func runningTagBatch(t *testing.T, c *Component, h *fakeHost) {
	t.Helper()
	_ = c.BeginTagConfirmation(h, TagSpec{Key: "Team", Value: "blue"}, c.SelectedTagTargets(h))
	_ = c.SubmitTagBatch(h)
	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Fatalf("batch status = %d, want running", c.DeleteBatch.Status)
	}
}

func TestTagBatchNoOpRowsCompleteWithoutWaiter(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{Delete: config.DeleteConfig{ParallelChunkSize: 2}})
	runningTagBatch(t, &c, h)

	// An empty token is the "already in the desired state" path: the row
	// completes with no UpdateResource waiter armed.
	for index := 0; index < 2; index++ {
		_ = c.HandleDeleteBatchStarted(h, DeleteBatchStartedMsg{
			BatchID: c.DeleteBatch.ID, Gen: h.snap.Gen, Index: index, Target: c.DeleteBatch.Targets[index],
		})
	}

	if c.DeleteBatch.Status != DeleteBatchCompleted {
		t.Fatalf("batch status = %d, want completed", c.DeleteBatch.Status)
	}
	if !strings.Contains(h.lastStatus(), "tagged 2 resource(s)") {
		t.Errorf("status = %q, want the tag completion summary", h.lastStatus())
	}
	if h.reloads != 1 {
		t.Errorf("reloads = %d, want the post-batch refresh", h.reloads)
	}
	if h.browseComp.List.MarkCount() != 0 {
		t.Error("marks should clear after the batch")
	}
}

func TestTagBatchFailureOpensTagFlavoredDecision(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{Delete: config.DeleteConfig{ParallelChunkSize: 2}})
	runningTagBatch(t, &c, h)

	_ = c.HandleDeleteBatchDone(h, DeleteBatchDoneMsg{
		BatchID: c.DeleteBatch.ID, Gen: h.snap.Gen, Index: 0,
		Target: c.DeleteBatch.Targets[0], Err: errors.New("AccessDenied"),
	})

	if c.DeleteBatch.Status != DeleteBatchPaused {
		t.Fatalf("batch status = %d, want paused", c.DeleteBatch.Status)
	}
	if !h.openedOverlay(OverlayDeleteError) {
		t.Fatal("the shared decision overlay should open")
	}
	if view := c.DeleteError.View(h, c.DeleteBatch); !strings.Contains(view, "Tag update failed") {
		t.Errorf("decision view should carry the tag title:\n%s", view)
	}
}

func TestConfirmTagsViewListsRowsAndDanger(t *testing.T) {
	h := taggableHost(t)
	c := New(Options{})
	_ = c.BeginTagConfirmation(h, TagSpec{Key: "Team", Value: "blue"}, c.SelectedTagTargets(h))
	c.Confirm.SetSize(100, 30)

	view := c.Confirm.View(h)
	for _, want := range []string{
		`Tag update — set tag "Team" = "blue"`,
		"2 marked resources:",
		"id-a", "id-b",
		"This modifies the Tags property of 2 resources via UpdateResource.",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("confirm view missing %q:\n%s", want, view)
		}
	}
}

// recordingTagClients fake the per-target chain for TagBatchStartCmd.
type recordingGetter struct {
	detail string
	err    error
}

func (g recordingGetter) GetDetail(ctx context.Context, typeName, identifier string) (string, error) {
	return g.detail, g.err
}

type recordingMutator struct {
	patches []string
	token   string
	err     error
}

func (m *recordingMutator) CreateResource(ctx context.Context, typeName, desiredState string) (string, string, error) {
	return "", "", errors.New("unexpected CreateResource")
}

func (m *recordingMutator) DeleteResource(ctx context.Context, typeName, identifier string) (string, error) {
	return "", errors.New("unexpected DeleteResource")
}

func (m *recordingMutator) UpdateResource(ctx context.Context, typeName, identifier, patchDocument string) (string, error) {
	m.patches = append(m.patches, patchDocument)
	return m.token, m.err
}

func TestTagBatchStartCmdFetchesPatchesAndUpdates(t *testing.T) {
	target := DeleteTarget{Ref: browse.Ref{Identifier: "id-a"}, TypeName: "AWS::S3::Bucket"}
	getter := recordingGetter{detail: `{"Id":"id-a","Tags":[{"Key":"Env","Value":"dev"}]}`}
	mut := &recordingMutator{token: "tok-1"}

	msg := TagBatchStartCmd(getter, mut, 7, 3, 0, target, TagSpec{Key: "Team", Value: "blue"})()

	started, ok := msg.(DeleteBatchStartedMsg)
	if !ok || started.Err != nil {
		t.Fatalf("msg = %#v, want a successful start", msg)
	}
	if started.BatchID != 7 || started.Gen != 3 || started.Token != "tok-1" {
		t.Fatalf("started = %+v, want batch/gen/token attribution", started)
	}
	if len(mut.patches) != 1 || mut.patches[0] != `[{"op":"add","path":"/Tags/-","value":{"Key":"Team","Value":"blue"}}]` {
		t.Fatalf("patches = %v, want the appended tag element", mut.patches)
	}
}

func TestTagBatchStartCmdSkipsAlreadySatisfiedRows(t *testing.T) {
	target := DeleteTarget{Ref: browse.Ref{Identifier: "id-a"}, TypeName: "AWS::S3::Bucket"}
	getter := recordingGetter{detail: `{"Tags":{"Team":"blue"}}`}
	mut := &recordingMutator{token: "tok-1"}

	msg := TagBatchStartCmd(getter, mut, 1, 1, 0, target, TagSpec{Key: "Team", Value: "blue"})()

	started := msg.(DeleteBatchStartedMsg)
	if started.Err != nil || started.Token != "" {
		t.Fatalf("started = %+v, want the empty-token no-op success", started)
	}
	if len(mut.patches) != 0 {
		t.Fatalf("patches = %v, want NO UpdateResource for a satisfied row", mut.patches)
	}
}

func TestTagBatchStartCmdReportsFetchAndPatchErrors(t *testing.T) {
	target := DeleteTarget{Ref: browse.Ref{Identifier: "id-a"}, TypeName: "AWS::S3::Bucket"}

	msg := TagBatchStartCmd(recordingGetter{err: errors.New("boom")}, &recordingMutator{}, 1, 1, 0, target, TagSpec{Key: "K"})()
	if started := msg.(DeleteBatchStartedMsg); started.Err == nil {
		t.Error("fetch failure should report Err")
	}

	msg = TagBatchStartCmd(recordingGetter{detail: `{"Tags":"prod"}`}, &recordingMutator{}, 1, 1, 0, target, TagSpec{Key: "K"})()
	if started := msg.(DeleteBatchStartedMsg); started.Err == nil || !strings.Contains(started.Err.Error(), "unsupported shape") {
		t.Errorf("unsupported shape should report Err, got %+v", started)
	}
}

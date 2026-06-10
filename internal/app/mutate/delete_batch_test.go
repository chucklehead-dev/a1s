package mutate

// Package-boundary tests for the chunked delete batch state machine, driven
// through the fakeHost seam: confirmation arming, chunk launching, success
// and failure handling, the paused-batch decisions, and stale-result drops.
// Root-model integration coverage stays in cmd/a1s.

import (
	"errors"
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

func newDeleteComponent(chunkSize int, ignoreDefault bool) *Component {
	c := New(Options{Delete: config.DeleteConfig{
		ParallelChunkSize:          chunkSize,
		IgnoreFurtherErrorsDefault: ignoreDefault,
	}})
	return &c
}

func deleteTargets(n int) []DeleteTarget {
	out := make([]DeleteTarget, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, DeleteTarget{
			Ref:      browse.Ref{Identifier: "id-" + string(rune('a'+i))},
			TypeName: "AWS::S3::Bucket",
		})
	}
	return out
}

// runningBatch arms and submits a batch so tests start from Running state.
func runningBatch(t *testing.T, c *Component, h *fakeHost, targets int) {
	t.Helper()
	_ = c.BeginDeleteConfirmation(h, deleteTargets(targets))
	if c.DeleteBatch.Status != DeleteBatchConfirming {
		t.Fatalf("batch status after begin = %d, want confirming", c.DeleteBatch.Status)
	}
	_ = c.SubmitDeleteBatch(h)
	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Fatalf("batch status after submit = %d, want running", c.DeleteBatch.Status)
	}
}

func TestBeginDeleteConfirmationArmsBatch(t *testing.T) {
	c := newDeleteComponent(2, true)
	h := newFakeHost()

	_ = c.BeginDeleteConfirmation(h, deleteTargets(3))

	if c.DeleteBatch.Status != DeleteBatchConfirming {
		t.Errorf("status = %d, want confirming", c.DeleteBatch.Status)
	}
	if c.DeleteBatch.ChunkSize != 2 {
		t.Errorf("chunk size = %d, want 2 (from session delete config)", c.DeleteBatch.ChunkSize)
	}
	if !c.DeleteBatch.IgnoreFurtherErrors {
		t.Error("IgnoreFurtherErrors should seed from the config default")
	}
	if !h.openedOverlay(OverlayConfirm) {
		t.Error("confirm overlay should open")
	}
}

func TestBeginDeleteConfirmationIgnoresEmptyTargets(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()

	_ = c.BeginDeleteConfirmation(h, nil)

	if c.DeleteBatch.Status != DeleteBatchNone {
		t.Errorf("status = %d, want none", c.DeleteBatch.Status)
	}
	if len(h.opened) != 0 {
		t.Errorf("no overlay should open, got %v", h.opened)
	}
}

func TestCancelDeleteConfirmationResetsBatch(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()
	_ = c.BeginDeleteConfirmation(h, deleteTargets(2))

	c.CancelDeleteConfirmation(h)

	if c.DeleteBatch.Status != DeleteBatchNone {
		t.Errorf("status = %d, want none after cancel", c.DeleteBatch.Status)
	}
	if h.goBacks != 1 {
		t.Errorf("goBacks = %d, want 1", h.goBacks)
	}
}

func TestSubmitDeleteBatchLaunchesFirstChunk(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()
	runningBatch(t, c, h, 5)

	if got := len(c.DeleteBatch.InFlight); got != 2 {
		t.Errorf("in-flight = %d, want chunk size 2", got)
	}
	if c.DeleteBatch.Next != 2 {
		t.Errorf("next = %d, want 2", c.DeleteBatch.Next)
	}
	if h.closed != 1 {
		t.Errorf("confirm overlay closes on submit, closed = %d", h.closed)
	}
	if !strings.Contains(h.lastStatus(), "deleting 5 resource(s)") {
		t.Errorf("status = %q, want batch progress", h.lastStatus())
	}
}

func TestSubmitDeleteBatchRequiresConfirmingState(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()

	if cmd := c.SubmitDeleteBatch(h); cmd != nil {
		t.Error("submit without a confirming batch should be a no-op")
	}
}

func TestDeleteBatchRunsToCompletion(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()
	runningBatch(t, c, h, 2)

	for index := 0; index < 2; index++ {
		_ = c.HandleDeleteBatchStarted(h, DeleteBatchStartedMsg{
			BatchID: c.DeleteBatch.ID,
			Gen:     h.snap.Gen,
			Index:   index,
			Target:  c.DeleteBatch.Targets[index],
			// An empty token is the no-waiter success path.
		})
	}

	if c.DeleteBatch.Status != DeleteBatchCompleted {
		t.Fatalf("status = %d, want completed", c.DeleteBatch.Status)
	}
	if len(c.DeleteBatch.Completed) != 2 {
		t.Errorf("completed = %d, want 2", len(c.DeleteBatch.Completed))
	}
	if h.reloads != 1 {
		t.Errorf("reloads = %d, want 1 (list refresh after batch)", h.reloads)
	}
	if !strings.Contains(h.lastStatus(), "deleted 2 resource(s)") {
		t.Errorf("status = %q, want completion summary", h.lastStatus())
	}
	if h.lastBusy() {
		t.Error("spinner should clear when the batch completes")
	}
}

func TestDeleteBatchFailurePausesAndOpensDecisionOverlay(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()
	runningBatch(t, c, h, 2)

	_ = c.HandleDeleteBatchDone(h, DeleteBatchDoneMsg{
		BatchID: c.DeleteBatch.ID,
		Gen:     h.snap.Gen,
		Index:   0,
		Target:  c.DeleteBatch.Targets[0],
		Err:     errors.New("AccessDenied"),
	})

	if c.DeleteBatch.Status != DeleteBatchPaused {
		t.Fatalf("status = %d, want paused", c.DeleteBatch.Status)
	}
	if c.DeleteBatch.FailedIndex != 0 {
		t.Errorf("failed index = %d, want 0", c.DeleteBatch.FailedIndex)
	}
	if len(c.DeleteBatch.Failures) != 1 {
		t.Errorf("failures = %d, want 1", len(c.DeleteBatch.Failures))
	}
	if !h.openedOverlay(OverlayDeleteError) {
		t.Error("delete-error overlay should open on first failure")
	}
}

func TestDeleteBatchIgnoreFurtherErrorsContinues(t *testing.T) {
	c := newDeleteComponent(1, true)
	h := newFakeHost()
	runningBatch(t, c, h, 3)

	_ = c.HandleDeleteBatchDone(h, DeleteBatchDoneMsg{
		BatchID: c.DeleteBatch.ID,
		Gen:     h.snap.Gen,
		Index:   0,
		Target:  c.DeleteBatch.Targets[0],
		Err:     errors.New("boom"),
	})

	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Fatalf("status = %d, want running (failure ignored)", c.DeleteBatch.Status)
	}
	if h.openedOverlay(OverlayDeleteError) {
		t.Error("no decision overlay when ignoring further errors")
	}
	if len(c.DeleteBatch.Failures) != 1 {
		t.Errorf("failures = %d, want 1 recorded", len(c.DeleteBatch.Failures))
	}
	if c.DeleteBatch.Next != 2 {
		t.Errorf("next = %d, want 2 (next target launched)", c.DeleteBatch.Next)
	}
}

func pausedBatch(t *testing.T, c *Component, h *fakeHost) {
	t.Helper()
	runningBatch(t, c, h, 3)
	_ = c.HandleDeleteBatchDone(h, DeleteBatchDoneMsg{
		BatchID: c.DeleteBatch.ID,
		Gen:     h.snap.Gen,
		Index:   0,
		Target:  c.DeleteBatch.Targets[0],
		Err:     errors.New("boom"),
	})
	if c.DeleteBatch.Status != DeleteBatchPaused {
		t.Fatalf("status = %d, want paused", c.DeleteBatch.Status)
	}
}

func TestResolveDeleteBatchFailureAbort(t *testing.T) {
	c := newDeleteComponent(1, false)
	h := newFakeHost()
	pausedBatch(t, c, h)

	_ = c.ResolveDeleteBatchFailure(h, DeleteFailureAbort, false)

	if c.DeleteBatch.Status != DeleteBatchAborted {
		t.Errorf("status = %d, want aborted", c.DeleteBatch.Status)
	}
	if !strings.Contains(h.lastStatus(), "aborted") {
		t.Errorf("status = %q, want abort summary", h.lastStatus())
	}
}

func TestResolveDeleteBatchFailureRetryRelaunchesFailedTarget(t *testing.T) {
	c := newDeleteComponent(1, false)
	h := newFakeHost()
	pausedBatch(t, c, h)
	failed := c.DeleteBatch.FailedIndex

	_ = c.ResolveDeleteBatchFailure(h, DeleteFailureRetry, false)

	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Fatalf("status = %d, want running", c.DeleteBatch.Status)
	}
	if _, ok := c.DeleteBatch.InFlight[failed]; !ok {
		t.Errorf("failed target %d should be back in flight on retry", failed)
	}
	if c.DeleteBatch.FailedIndex != -1 {
		t.Errorf("failed index = %d, want -1 after resolve", c.DeleteBatch.FailedIndex)
	}
}

func TestResolveDeleteBatchFailureContinueSkipsFailedTarget(t *testing.T) {
	c := newDeleteComponent(1, false)
	h := newFakeHost()
	pausedBatch(t, c, h)
	failed := c.DeleteBatch.FailedIndex

	_ = c.ResolveDeleteBatchFailure(h, DeleteFailureContinue, true)

	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Fatalf("status = %d, want running", c.DeleteBatch.Status)
	}
	if _, ok := c.DeleteBatch.InFlight[failed]; ok {
		t.Errorf("failed target %d should not relaunch on continue", failed)
	}
	if !c.DeleteBatch.IgnoreFurtherErrors {
		t.Error("the overlay's ignore-further-errors choice should persist")
	}
}

func TestDeleteBatchDropsStaleResults(t *testing.T) {
	c := newDeleteComponent(2, false)
	h := newFakeHost()
	runningBatch(t, c, h, 2)

	stale := []DeleteBatchDoneMsg{
		{BatchID: c.DeleteBatch.ID + 1, Gen: h.snap.Gen, Index: 0}, // superseded batch
		{BatchID: c.DeleteBatch.ID, Gen: h.snap.Gen + 1, Index: 0}, // superseded browse gen
		{BatchID: c.DeleteBatch.ID, Gen: h.snap.Gen, Index: 99},    // out-of-range index
	}
	for _, msg := range stale {
		msg.Target = deleteTargets(1)[0]
		if cmd := c.HandleDeleteBatchDone(h, msg); cmd != nil {
			t.Errorf("stale msg %+v should be dropped", msg)
		}
	}

	if len(c.DeleteBatch.Completed) != 0 || len(c.DeleteBatch.Failures) != 0 {
		t.Errorf("stale results must not mutate the batch: completed=%d failures=%d",
			len(c.DeleteBatch.Completed), len(c.DeleteBatch.Failures))
	}
	if c.DeleteBatch.Status != DeleteBatchRunning {
		t.Errorf("status = %d, want still running", c.DeleteBatch.Status)
	}
}

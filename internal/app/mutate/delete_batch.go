package mutate

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// SelectedDeleteTargets resolves the targets a delete action applies to: the
// open detail resource on the detail screen, the marked rows when any, else
// the selected list row.
func (c *Component) SelectedDeleteTargets(h Host) []DeleteTarget {
	snap := h.Snapshot()
	if !snap.HasSession {
		return nil
	}
	if h.BodySurface() == BodyDetail {
		ref := h.Browse().Detail.Ref(snap.Scope)
		if ref.Identifier == "" {
			return nil
		}
		return []DeleteTarget{c.deleteTargetForRef(h, ref)}
	}
	if h.Browse().List.MarkCount() > 0 {
		return c.markedDeleteTargets(h)
	}
	ref := h.Browse().List.SelectedRef(h)
	if ref.Identifier == "" {
		return nil
	}
	return []DeleteTarget{c.deleteTargetForRef(h, ref)}
}

func (c *Component) markedDeleteTargets(h Host) []DeleteTarget {
	refs := h.Browse().List.MarkedRefs(h)
	if len(refs) == 0 {
		return nil
	}
	targets := make([]DeleteTarget, 0, len(refs))
	for _, ref := range refs {
		targets = append(targets, c.deleteTargetForRef(h, ref))
	}
	return targets
}

func (c *Component) deleteTargetForRef(h Host, ref browse.Ref) DeleteTarget {
	snap := h.Snapshot()
	ref = ref.WithScopeFallback(snap.Scope)
	origin := h.Origin(ref.Scope)
	return DeleteTarget{
		Ref:          ref,
		TypeName:     snap.TypeName,
		ContextAlias: origin.Context,
		Identity:     origin.Identity,
		Region:       origin.Region,
	}
}

// BeginDeleteConfirmation arms a fresh batch over targets and opens the
// shared confirmation overlay.
func (c *Component) BeginDeleteConfirmation(h Host, targets []DeleteTarget) tea.Cmd {
	snap := h.Snapshot()
	if len(targets) == 0 || !snap.HasSession {
		return nil
	}
	cfg := c.Session.Delete
	c.DeleteSeq++
	c.DeleteBatch = DeleteBatchState{
		ID:                  c.DeleteSeq,
		Targets:             targets,
		Status:              DeleteBatchConfirming,
		IgnoreFurtherErrors: cfg.IgnoreFurtherErrorsDefault,
		ChunkSize:           cfg.ParallelChunkSize,
		InFlight:            make(map[int]DeleteTarget),
		Completed:           make(map[int]struct{}),
		FailedIndex:         -1,
	}
	c.Confirm.OpenDeleteBatch(snap.TypeName, targets)
	h.OpenOverlay(OverlayConfirm)
	h.SetStatus("")
	return nil
}

// SubmitDeleteBatch starts the confirmed batch: close the overlay, step back
// from an open detail view, and launch the first chunk.
func (c *Component) SubmitDeleteBatch(h Host) tea.Cmd {
	if len(c.DeleteBatch.Targets) == 0 || c.DeleteBatch.Status != DeleteBatchConfirming {
		return nil
	}
	h.CloseOverlay()
	var nav tea.Cmd
	if h.BodySurface() == BodyDetail {
		nav = h.GoBack()
	}
	c.DeleteBatch.Status = DeleteBatchRunning
	if len(c.DeleteBatch.Targets) == 1 {
		h.SetStatus("deleting " + c.DeleteBatch.Targets[0].Ref.Identifier + "…")
	} else {
		h.SetStatus(fmt.Sprintf("deleting %d resource(s)…", len(c.DeleteBatch.Targets)))
	}
	return tea.Batch(nav, h.SetBusy(true), c.launchNextDeleteChunk(h))
}

// CancelDeleteConfirmation discards a not-yet-running batch and steps back.
func (c *Component) CancelDeleteConfirmation(h Host) {
	if c.DeleteBatch.Status == DeleteBatchConfirming {
		c.DeleteBatch = DeleteBatchState{}
	}
	h.GoBack()
}

func (c *Component) launchNextDeleteChunk(h Host) tea.Cmd {
	if c.DeleteBatch.Status != DeleteBatchRunning {
		return nil
	}
	if c.DeleteBatch.ChunkSize <= 0 {
		c.DeleteBatch.ChunkSize = config.DefaultDeleteParallelChunkSize
	}
	var cmds []tea.Cmd
	for len(c.DeleteBatch.InFlight) < c.DeleteBatch.ChunkSize && c.DeleteBatch.Next < len(c.DeleteBatch.Targets) {
		index := c.DeleteBatch.Next
		c.DeleteBatch.Next++
		cmds = append(cmds, c.launchDeleteTarget(h, index))
	}
	if len(cmds) == 0 && len(c.DeleteBatch.InFlight) == 0 && c.DeleteBatch.Next >= len(c.DeleteBatch.Targets) {
		return c.finishDeleteBatch(h)
	}
	h.SetBusy(len(c.DeleteBatch.InFlight) > 0)
	return tea.Batch(cmds...)
}

func (c *Component) launchDeleteTarget(h Host, index int) tea.Cmd {
	target := c.DeleteBatch.Targets[index]
	c.DeleteBatch.InFlight[index] = target
	mut, err := h.Mutator(target.Ref.Scope)
	if err != nil {
		batchID, gen := c.DeleteBatch.ID, h.Snapshot().Gen
		return func() tea.Msg {
			return DeleteBatchStartedMsg{BatchID: batchID, Gen: gen, Index: index, Target: target, Err: err}
		}
	}
	return DeleteBatchStartCmd(mut, c.DeleteBatch.ID, h.Snapshot().Gen, index, target)
}

func (c *Component) HandleDeleteBatchStarted(h Host, msg DeleteBatchStartedMsg) tea.Cmd {
	if !c.deleteBatchAccepts(h, msg.BatchID, msg.Gen, msg.Index) {
		return nil
	}
	if msg.Err != nil {
		return c.deleteBatchTargetFailed(h, msg.Index, msg.Target, msg.Err)
	}
	if msg.Token == "" {
		c.deleteBatchTargetSucceeded(msg.Index)
		return c.launchNextDeleteChunk(h)
	}
	waiter, err := h.MutationWaiter(msg.Target.Ref.Scope)
	if err != nil {
		return c.deleteBatchTargetFailed(h, msg.Index, msg.Target, err)
	}
	return AwaitDeleteBatchMutationCmd(waiter, msg.BatchID, msg.Gen, msg.Index, msg.Target, msg.Token)
}

func (c *Component) HandleDeleteBatchDone(h Host, msg DeleteBatchDoneMsg) tea.Cmd {
	if !c.deleteBatchAccepts(h, msg.BatchID, msg.Gen, msg.Index) {
		return nil
	}
	if msg.Err != nil {
		return c.deleteBatchTargetFailed(h, msg.Index, msg.Target, msg.Err)
	}
	c.deleteBatchTargetSucceeded(msg.Index)
	return c.launchNextDeleteChunk(h)
}

func (c *Component) deleteBatchAccepts(h Host, batchID, gen, index int) bool {
	snap := h.Snapshot()
	if !snap.HasSession || batchID != c.DeleteBatch.ID || gen != snap.Gen {
		return false
	}
	if index < 0 || index >= len(c.DeleteBatch.Targets) {
		return false
	}
	return c.DeleteBatch.Status == DeleteBatchRunning || c.DeleteBatch.Status == DeleteBatchPaused
}

func (c *Component) deleteBatchTargetSucceeded(index int) {
	delete(c.DeleteBatch.InFlight, index)
	c.DeleteBatch.Completed[index] = struct{}{}
}

func (c *Component) deleteBatchTargetFailed(h Host, index int, target DeleteTarget, err error) tea.Cmd {
	delete(c.DeleteBatch.InFlight, index)
	reason := awserror.Format(err)
	c.DeleteBatch.Failures = append(c.DeleteBatch.Failures, DeleteFailure{Target: target, Reason: reason})
	if c.DeleteBatch.IgnoreFurtherErrors {
		return c.launchNextDeleteChunk(h)
	}
	if c.DeleteBatch.Status != DeleteBatchPaused {
		c.DeleteBatch.Status = DeleteBatchPaused
		c.DeleteBatch.FailedIndex = index
		c.DeleteBatch.LastError = reason
		c.DeleteError.Open(c.DeleteBatch.IgnoreFurtherErrors)
		h.OpenOverlay(OverlayDeleteError)
	}
	h.SetBusy(len(c.DeleteBatch.InFlight) > 0)
	return nil
}

// ResolveDeleteBatchFailure applies the paused-batch decision overlay's
// outcome: abort the batch, retry the failed target, or continue past it.
func (c *Component) ResolveDeleteBatchFailure(h Host, decision DeleteFailureDecision, ignoreFurtherErrors bool) tea.Cmd {
	if c.DeleteBatch.Status != DeleteBatchPaused {
		return nil
	}
	c.DeleteBatch.IgnoreFurtherErrors = ignoreFurtherErrors
	h.CloseOverlay()
	switch decision {
	case DeleteFailureAbort:
		c.DeleteBatch.Status = DeleteBatchAborted
		c.DeleteBatch.AbortedWithInflightDeletes = len(c.DeleteBatch.InFlight) > 0
		h.SetBusy(len(c.DeleteBatch.InFlight) > 0)
		h.SetStatus(fmt.Sprintf("delete batch aborted after %d/%d succeeded", len(c.DeleteBatch.Completed), len(c.DeleteBatch.Targets)))
		return nil
	case DeleteFailureRetry:
		index := c.DeleteBatch.FailedIndex
		c.DeleteBatch.FailedIndex = -1
		c.DeleteBatch.LastError = ""
		c.DeleteBatch.Status = DeleteBatchRunning
		return tea.Batch(h.SetBusy(true), c.launchDeleteTarget(h, index))
	default:
		c.DeleteBatch.FailedIndex = -1
		c.DeleteBatch.LastError = ""
		c.DeleteBatch.Status = DeleteBatchRunning
		return tea.Batch(h.SetBusy(true), c.launchNextDeleteChunk(h))
	}
}

func (c *Component) finishDeleteBatch(h Host) tea.Cmd {
	c.DeleteBatch.Status = DeleteBatchCompleted
	c.DeleteBatch.CompletedRefreshStarted = true
	h.SetBusy(false)
	total := len(c.DeleteBatch.Targets)
	failed := len(c.DeleteBatch.Failures)
	if failed > 0 {
		h.SetStatus(fmt.Sprintf("deleted %d/%d resource(s); %d failed", total-failed, total, failed))
	} else {
		h.SetStatus(fmt.Sprintf("deleted %d resource(s)", total))
	}
	h.Browse().List.ClearMarks(h)
	return h.Reload()
}

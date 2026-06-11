package mutate

// The chunked row-batch state machine. Named for its first consumer — the
// delete batch — but shared with the bulk tag editor (see BatchOp in
// session.go and flow_tags.go): arming, chunked parallel launch, per-target
// origin-scope routing, the pause-on-error decision flow, stale-result
// guards, and the post-batch refresh are all op-agnostic. Only the
// per-target command (launchDeleteTarget), the status verbs, and the tag
// batch's detail invalidation discriminate on the op.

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
	c.armBatch(BatchDelete, TagSpec{}, targets)
	c.Confirm.OpenDeleteBatch(snap.TypeName, targets)
	h.OpenOverlay(OverlayConfirm)
	h.SetStatus("")
	return nil
}

// armBatch resets the row-batch state machine to a fresh confirming batch.
// The chunk size and the ignore-further-errors seed come from the delete
// config for BOTH ops — they shape batch pacing/error policy, not delete
// semantics.
func (c *Component) armBatch(op BatchOp, spec TagSpec, targets []DeleteTarget) {
	cfg := c.Session.Delete
	c.DeleteSeq++
	c.DeleteBatch = DeleteBatchState{
		ID:                  c.DeleteSeq,
		Op:                  op,
		Tag:                 spec,
		Targets:             targets,
		Status:              DeleteBatchConfirming,
		IgnoreFurtherErrors: cfg.IgnoreFurtherErrorsDefault,
		ChunkSize:           cfg.ParallelChunkSize,
		InFlight:            make(map[int]DeleteTarget),
		Completed:           make(map[int]struct{}),
		FailedIndex:         -1,
	}
}

// SubmitDeleteBatch starts the confirmed delete batch (the tag editor's
// confirm submits through SubmitTagBatch; both run submitBatch).
func (c *Component) SubmitDeleteBatch(h Host) tea.Cmd {
	if c.DeleteBatch.Op != BatchDelete {
		return nil
	}
	return c.submitBatch(h)
}

// submitBatch starts a confirmed batch: close the overlay, step back from an
// open detail view, and launch the first chunk.
func (c *Component) submitBatch(h Host) tea.Cmd {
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
		h.SetStatus(c.DeleteBatch.Op.Verbing() + " " + c.DeleteBatch.Targets[0].Ref.Identifier + "…")
	} else {
		h.SetStatus(fmt.Sprintf("%s %d resource(s)…", c.DeleteBatch.Op.Verbing(), len(c.DeleteBatch.Targets)))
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

// launchDeleteTarget puts one target in flight and issues its per-target
// command for the batch's op. Tag targets resolve a priority detail getter
// AND a mutator through the row's ORIGIN scope (the same routing as delete).
func (c *Component) launchDeleteTarget(h Host, index int) tea.Cmd {
	target := c.DeleteBatch.Targets[index]
	c.DeleteBatch.InFlight[index] = target
	batchID, gen := c.DeleteBatch.ID, h.Snapshot().Gen
	startErr := func(err error) tea.Cmd {
		return func() tea.Msg {
			return DeleteBatchStartedMsg{BatchID: batchID, Gen: gen, Index: index, Target: target, Err: err}
		}
	}
	mut, err := h.Mutator(target.Ref.Scope)
	if err != nil {
		return startErr(err)
	}
	if c.DeleteBatch.Op == BatchTag {
		getter, err := h.PriorityDetailGetter(target.Ref.Scope)
		if err != nil {
			return startErr(err)
		}
		return TagBatchStartCmd(getter, mut, batchID, gen, index, target, c.DeleteBatch.Tag)
	}
	return DeleteBatchStartCmd(mut, batchID, gen, index, target)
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
		h.SetStatus(fmt.Sprintf("%s batch aborted after %d/%d succeeded", c.DeleteBatch.Op.Noun(), len(c.DeleteBatch.Completed), len(c.DeleteBatch.Targets)))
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
		h.SetStatus(fmt.Sprintf("%s %d/%d resource(s); %d failed", c.DeleteBatch.Op.Verbed(), total-failed, total, failed))
	} else {
		h.SetStatus(fmt.Sprintf("%s %d resource(s)", c.DeleteBatch.Op.Verbed(), total))
	}
	// A tag batch leaves the rows in place with changed properties: drop each
	// completed target's cached detail so the reloaded list (and its sparse
	// tag columns) re-fetches fresh state instead of repainting the cache.
	if c.DeleteBatch.Op == BatchTag {
		if sess := h.Session(); sess.Fetch != nil {
			for index := range c.DeleteBatch.Completed {
				target := c.DeleteBatch.Targets[index]
				sess.Fetch.Invalidate(target.Ref.Scope.CacheKey(), target.TypeName, target.Ref.Identifier)
			}
		}
	}
	h.Browse().List.ClearMarks(h)
	return h.Reload()
}

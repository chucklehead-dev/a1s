package main

import (
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// The delete-batch state machine types live in internal/app/mutate; these
// aliases keep the package-local names while the cluster migrates.
type deleteBatchStatus = mutate.DeleteBatchStatus

const (
	deleteBatchNone       = mutate.DeleteBatchNone
	deleteBatchConfirming = mutate.DeleteBatchConfirming
	deleteBatchRunning    = mutate.DeleteBatchRunning
	deleteBatchPaused     = mutate.DeleteBatchPaused
	deleteBatchCompleted  = mutate.DeleteBatchCompleted
	deleteBatchAborted    = mutate.DeleteBatchAborted
)

// deleteTarget aliases the mutate cluster's batch-target type.
type deleteTarget = mutate.DeleteTarget

type deleteFailure = mutate.DeleteFailure

type deleteBatchState = mutate.DeleteBatchState

type deleteBatchStartedMsg = mutate.DeleteBatchStartedMsg

type deleteBatchDoneMsg = mutate.DeleteBatchDoneMsg

func (m *model) markedDeleteTargets() []deleteTarget {
	refs := m.browse.List.MarkedRefs(m)
	if len(refs) == 0 {
		return nil
	}
	targets := make([]deleteTarget, 0, len(refs))
	for _, ref := range refs {
		targets = append(targets, m.deleteTargetForRef(ref))
	}
	return targets
}

func (m *model) selectedDeleteTargets() []deleteTarget {
	if m.aws == nil {
		return nil
	}
	if m.state == screenResourceDetail {
		ref := m.browse.Detail.Ref(m.browseScope())
		if ref.Identifier == "" {
			return nil
		}
		return []deleteTarget{m.deleteTargetForRef(ref)}
	}
	if m.browse.List.MarkCount() > 0 {
		return m.markedDeleteTargets()
	}
	ref := m.browse.List.SelectedRef(m)
	if ref.Identifier == "" {
		return nil
	}
	return []deleteTarget{m.deleteTargetForRef(ref)}
}

func (m *model) deleteTargetForRef(ref resourceRef) deleteTarget {
	ref = ref.WithScopeFallback(m.browseScope())
	origin := m.originForScope(ref.Scope)
	typeName := ""
	if m.aws != nil {
		typeName = m.aws.typeName
	}
	return deleteTarget{
		Ref:          ref,
		TypeName:     typeName,
		ContextAlias: origin.Context,
		Identity:     origin.Identity,
		Region:       origin.Region,
	}
}

func (m *model) beginDeleteConfirmation(targets []deleteTarget) tea.Cmd {
	if len(targets) == 0 || m.aws == nil {
		return nil
	}
	cfg := m.cfg.DeleteConfig()
	m.mutate.DeleteSeq++
	m.mutate.DeleteBatch = deleteBatchState{
		ID:                  m.mutate.DeleteSeq,
		Targets:             targets,
		Status:              deleteBatchConfirming,
		IgnoreFurtherErrors: cfg.IgnoreFurtherErrorsDefault,
		ChunkSize:           cfg.ParallelChunkSize,
		InFlight:            make(map[int]deleteTarget),
		Completed:           make(map[int]struct{}),
		FailedIndex:         -1,
	}
	m.overlay = overlayConfirm
	m.status = ""
	m.mutate.Confirm.OpenDeleteBatch(m.aws.typeName, targets)
	m.propagateSize()
	return nil
}

func (m *model) submitDeleteBatch() tea.Cmd {
	if len(m.mutate.DeleteBatch.Targets) == 0 || m.mutate.DeleteBatch.Status != deleteBatchConfirming {
		return nil
	}
	m.closeOverlay()
	var nav tea.Cmd
	if m.state == screenResourceDetail {
		nav = m.goBack()
	}
	m.mutate.DeleteBatch.Status = deleteBatchRunning
	if len(m.mutate.DeleteBatch.Targets) == 1 {
		m.status = "deleting " + m.mutate.DeleteBatch.Targets[0].Ref.Identifier + "…"
	} else {
		m.status = fmt.Sprintf("deleting %d resource(s)…", len(m.mutate.DeleteBatch.Targets))
	}
	m.spinnerActive = true
	return tea.Batch(nav, m.spinner.Tick, m.launchNextDeleteChunk())
}

func (m *model) cancelDeleteConfirmation() {
	if m.mutate.DeleteBatch.Status == deleteBatchConfirming {
		m.mutate.DeleteBatch = deleteBatchState{}
	}
	m.goBack()
}

func (m *model) launchNextDeleteChunk() tea.Cmd {
	if m.mutate.DeleteBatch.Status != deleteBatchRunning {
		return nil
	}
	if m.mutate.DeleteBatch.ChunkSize <= 0 {
		m.mutate.DeleteBatch.ChunkSize = config.DefaultDeleteParallelChunkSize
	}
	var cmds []tea.Cmd
	for len(m.mutate.DeleteBatch.InFlight) < m.mutate.DeleteBatch.ChunkSize && m.mutate.DeleteBatch.Next < len(m.mutate.DeleteBatch.Targets) {
		index := m.mutate.DeleteBatch.Next
		m.mutate.DeleteBatch.Next++
		cmds = append(cmds, m.launchDeleteTarget(index))
	}
	if len(cmds) == 0 && len(m.mutate.DeleteBatch.InFlight) == 0 && m.mutate.DeleteBatch.Next >= len(m.mutate.DeleteBatch.Targets) {
		return m.finishDeleteBatch()
	}
	m.spinnerActive = len(m.mutate.DeleteBatch.InFlight) > 0
	return tea.Batch(cmds...)
}

func (m *model) launchDeleteTarget(index int) tea.Cmd {
	target := m.mutate.DeleteBatch.Targets[index]
	m.mutate.DeleteBatch.InFlight[index] = target
	mut, err := m.deleteTargetMutator(target)
	if err != nil {
		return func() tea.Msg {
			return deleteBatchStartedMsg{BatchID: m.mutate.DeleteBatch.ID, Gen: m.gen, Index: index, Target: target, Err: err}
		}
	}
	return deleteBatchStartCmd(mut, m.mutate.DeleteBatch.ID, m.gen, index, target)
}

func (m *model) deleteTargetMutator(target deleteTarget) (resourceMutator, error) {
	return m.mutatorForScope(target.Ref.Scope)
}

func (m *model) deleteTargetWaiter(target deleteTarget) (mutationWaiter, error) {
	return m.mutationWaiterForScope(target.Ref.Scope)
}

func (m *model) handleDeleteBatchStarted(msg deleteBatchStartedMsg) tea.Cmd {
	if !m.deleteBatchAccepts(msg.BatchID, msg.Gen, msg.Index) {
		return nil
	}
	if msg.Err != nil {
		return m.deleteBatchTargetFailed(msg.Index, msg.Target, msg.Err)
	}
	if msg.Token == "" {
		m.deleteBatchTargetSucceeded(msg.Index)
		return m.launchNextDeleteChunk()
	}
	waiter, err := m.deleteTargetWaiter(msg.Target)
	if err != nil {
		return m.deleteBatchTargetFailed(msg.Index, msg.Target, err)
	}
	return awaitDeleteBatchMutationCmd(waiter, msg.BatchID, msg.Gen, msg.Index, msg.Target, msg.Token)
}

func (m *model) handleDeleteBatchDone(msg deleteBatchDoneMsg) tea.Cmd {
	if !m.deleteBatchAccepts(msg.BatchID, msg.Gen, msg.Index) {
		return nil
	}
	if msg.Err != nil {
		return m.deleteBatchTargetFailed(msg.Index, msg.Target, msg.Err)
	}
	m.deleteBatchTargetSucceeded(msg.Index)
	return m.launchNextDeleteChunk()
}

func (m *model) deleteBatchAccepts(batchID, gen, index int) bool {
	if m.aws == nil || batchID != m.mutate.DeleteBatch.ID || gen != m.gen {
		return false
	}
	if index < 0 || index >= len(m.mutate.DeleteBatch.Targets) {
		return false
	}
	return m.mutate.DeleteBatch.Status == deleteBatchRunning || m.mutate.DeleteBatch.Status == deleteBatchPaused
}

func (m *model) deleteBatchTargetSucceeded(index int) {
	delete(m.mutate.DeleteBatch.InFlight, index)
	m.mutate.DeleteBatch.Completed[index] = struct{}{}
}

func (m *model) deleteBatchTargetFailed(index int, target deleteTarget, err error) tea.Cmd {
	delete(m.mutate.DeleteBatch.InFlight, index)
	reason := awserror.Format(err)
	m.mutate.DeleteBatch.Failures = append(m.mutate.DeleteBatch.Failures, deleteFailure{Target: target, Reason: reason})
	if m.mutate.DeleteBatch.IgnoreFurtherErrors {
		return m.launchNextDeleteChunk()
	}
	if m.mutate.DeleteBatch.Status != deleteBatchPaused {
		m.mutate.DeleteBatch.Status = deleteBatchPaused
		m.mutate.DeleteBatch.FailedIndex = index
		m.mutate.DeleteBatch.LastError = reason
		m.overlay = overlayDeleteError
		m.deleteError.open(m.mutate.DeleteBatch.IgnoreFurtherErrors)
		m.propagateSize()
	}
	m.spinnerActive = len(m.mutate.DeleteBatch.InFlight) > 0
	return nil
}

func (m *model) resolveDeleteBatchFailure(decision deleteFailureDecision, ignoreFurtherErrors bool) tea.Cmd {
	if m.mutate.DeleteBatch.Status != deleteBatchPaused {
		return nil
	}
	m.mutate.DeleteBatch.IgnoreFurtherErrors = ignoreFurtherErrors
	m.closeOverlay()
	switch decision {
	case deleteFailureAbort:
		m.mutate.DeleteBatch.Status = deleteBatchAborted
		m.mutate.DeleteBatch.AbortedWithInflightDeletes = len(m.mutate.DeleteBatch.InFlight) > 0
		m.spinnerActive = len(m.mutate.DeleteBatch.InFlight) > 0
		m.status = fmt.Sprintf("delete batch aborted after %d/%d succeeded", len(m.mutate.DeleteBatch.Completed), len(m.mutate.DeleteBatch.Targets))
		return nil
	case deleteFailureRetry:
		index := m.mutate.DeleteBatch.FailedIndex
		m.mutate.DeleteBatch.FailedIndex = -1
		m.mutate.DeleteBatch.LastError = ""
		m.mutate.DeleteBatch.Status = deleteBatchRunning
		m.spinnerActive = true
		return tea.Batch(m.spinner.Tick, m.launchDeleteTarget(index))
	default:
		m.mutate.DeleteBatch.FailedIndex = -1
		m.mutate.DeleteBatch.LastError = ""
		m.mutate.DeleteBatch.Status = deleteBatchRunning
		m.spinnerActive = true
		return tea.Batch(m.spinner.Tick, m.launchNextDeleteChunk())
	}
}

func (m *model) finishDeleteBatch() tea.Cmd {
	m.mutate.DeleteBatch.Status = deleteBatchCompleted
	m.mutate.DeleteBatch.CompletedRefreshStarted = true
	m.spinnerActive = false
	total := len(m.mutate.DeleteBatch.Targets)
	failed := len(m.mutate.DeleteBatch.Failures)
	if failed > 0 {
		m.status = fmt.Sprintf("deleted %d/%d resource(s); %d failed", total-failed, total, failed)
	} else {
		m.status = fmt.Sprintf("deleted %d resource(s)", total)
	}
	m.browse.List.ClearMarks(m)
	return m.reloadResourceList()
}

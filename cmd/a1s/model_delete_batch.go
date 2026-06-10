package main

import (
	"context"
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/awserror"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type deleteBatchStatus int

const (
	deleteBatchNone deleteBatchStatus = iota
	deleteBatchConfirming
	deleteBatchRunning
	deleteBatchPaused
	deleteBatchCompleted
	deleteBatchAborted
)

type deleteTarget struct {
	Ref          resourceRef
	TypeName     string
	ContextAlias string
	Identity     string
	Region       string
}

type deleteFailure struct {
	Target deleteTarget
	Reason string
}

type deleteBatchState struct {
	ID                         int
	Targets                    []deleteTarget
	Status                     deleteBatchStatus
	IgnoreFurtherErrors        bool
	ChunkSize                  int
	Next                       int
	InFlight                   map[int]deleteTarget
	Completed                  map[int]struct{}
	Failures                   []deleteFailure
	FailedIndex                int
	LastError                  string
	CompletedRefreshStarted    bool
	AbortedWithInflightDeletes bool
}

type deleteBatchStartedMsg struct {
	batchID int
	gen     int
	index   int
	target  deleteTarget
	token   string
	err     error
}

type deleteBatchDoneMsg struct {
	batchID int
	gen     int
	index   int
	target  deleteTarget
	err     error
}

func (s *resourceListScreen) markedDeleteTargets(m *model) []deleteTarget {
	if s.markCount() == 0 {
		return nil
	}
	targets := make([]deleteTarget, 0, s.markCount())
	for i, id := range s.ids {
		ref := resourceRef{Scope: s.scopeAt(m, i), Identifier: id}
		if !s.tbl.Marked(ref) {
			continue
		}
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
	if m.resourceList.markCount() > 0 {
		return m.resourceList.markedDeleteTargets(m)
	}
	ref := m.resourceList.selectedRef(m)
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
	m.deleteBatchSeq++
	m.deleteBatch = deleteBatchState{
		ID:                  m.deleteBatchSeq,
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
	m.confirm.openDeleteBatch(m.aws.typeName, targets)
	m.propagateSize()
	return nil
}

func (m *model) submitDeleteBatch() tea.Cmd {
	if len(m.deleteBatch.Targets) == 0 || m.deleteBatch.Status != deleteBatchConfirming {
		return nil
	}
	m.closeOverlay()
	var nav tea.Cmd
	if m.state == screenResourceDetail {
		nav = m.goBack()
	}
	m.deleteBatch.Status = deleteBatchRunning
	if len(m.deleteBatch.Targets) == 1 {
		m.status = "deleting " + m.deleteBatch.Targets[0].Ref.Identifier + "…"
	} else {
		m.status = fmt.Sprintf("deleting %d resource(s)…", len(m.deleteBatch.Targets))
	}
	m.spinnerActive = true
	return tea.Batch(nav, m.spinner.Tick, m.launchNextDeleteChunk())
}

func (m *model) cancelDeleteConfirmation() {
	if m.deleteBatch.Status == deleteBatchConfirming {
		m.deleteBatch = deleteBatchState{}
	}
	m.goBack()
}

func (m *model) launchNextDeleteChunk() tea.Cmd {
	if m.deleteBatch.Status != deleteBatchRunning {
		return nil
	}
	if m.deleteBatch.ChunkSize <= 0 {
		m.deleteBatch.ChunkSize = config.DefaultDeleteParallelChunkSize
	}
	var cmds []tea.Cmd
	for len(m.deleteBatch.InFlight) < m.deleteBatch.ChunkSize && m.deleteBatch.Next < len(m.deleteBatch.Targets) {
		index := m.deleteBatch.Next
		m.deleteBatch.Next++
		cmds = append(cmds, m.launchDeleteTarget(index))
	}
	if len(cmds) == 0 && len(m.deleteBatch.InFlight) == 0 && m.deleteBatch.Next >= len(m.deleteBatch.Targets) {
		return m.finishDeleteBatch()
	}
	m.spinnerActive = len(m.deleteBatch.InFlight) > 0
	return tea.Batch(cmds...)
}

func (m *model) launchDeleteTarget(index int) tea.Cmd {
	target := m.deleteBatch.Targets[index]
	m.deleteBatch.InFlight[index] = target
	mut, err := m.deleteTargetMutator(target)
	if err != nil {
		return func() tea.Msg {
			return deleteBatchStartedMsg{batchID: m.deleteBatch.ID, gen: m.gen, index: index, target: target, err: err}
		}
	}
	return deleteBatchStartCmd(mut, m.deleteBatch.ID, m.gen, index, target)
}

func (m *model) deleteTargetMutator(target deleteTarget) (resourceMutator, error) {
	return m.mutatorForScope(target.Ref.Scope)
}

func (m *model) deleteTargetWaiter(target deleteTarget) (mutationWaiter, error) {
	return m.mutationWaiterForScope(target.Ref.Scope)
}

func deleteBatchStartCmd(mut resourceMutator, batchID, gen, index int, target deleteTarget) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, err := mut.DeleteResource(ctx, target.TypeName, target.Ref.Identifier)
		return deleteBatchStartedMsg{batchID: batchID, gen: gen, index: index, target: target, token: token, err: err}
	}
}

func awaitDeleteBatchMutationCmd(w mutationWaiter, batchID, gen, index int, target deleteTarget, token string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), mutationWaitTimeout)
		defer cancel()
		err := w.Wait(ctx, token, mutationWaitTimeout)
		return deleteBatchDoneMsg{batchID: batchID, gen: gen, index: index, target: target, err: err}
	}
}

func (m *model) handleDeleteBatchStarted(msg deleteBatchStartedMsg) tea.Cmd {
	if !m.deleteBatchAccepts(msg.batchID, msg.gen, msg.index) {
		return nil
	}
	if msg.err != nil {
		return m.deleteBatchTargetFailed(msg.index, msg.target, msg.err)
	}
	if msg.token == "" {
		m.deleteBatchTargetSucceeded(msg.index)
		return m.launchNextDeleteChunk()
	}
	waiter, err := m.deleteTargetWaiter(msg.target)
	if err != nil {
		return m.deleteBatchTargetFailed(msg.index, msg.target, err)
	}
	return awaitDeleteBatchMutationCmd(waiter, msg.batchID, msg.gen, msg.index, msg.target, msg.token)
}

func (m *model) handleDeleteBatchDone(msg deleteBatchDoneMsg) tea.Cmd {
	if !m.deleteBatchAccepts(msg.batchID, msg.gen, msg.index) {
		return nil
	}
	if msg.err != nil {
		return m.deleteBatchTargetFailed(msg.index, msg.target, msg.err)
	}
	m.deleteBatchTargetSucceeded(msg.index)
	return m.launchNextDeleteChunk()
}

func (m *model) deleteBatchAccepts(batchID, gen, index int) bool {
	if m.aws == nil || batchID != m.deleteBatch.ID || gen != m.gen {
		return false
	}
	if index < 0 || index >= len(m.deleteBatch.Targets) {
		return false
	}
	return m.deleteBatch.Status == deleteBatchRunning || m.deleteBatch.Status == deleteBatchPaused
}

func (m *model) deleteBatchTargetSucceeded(index int) {
	delete(m.deleteBatch.InFlight, index)
	m.deleteBatch.Completed[index] = struct{}{}
}

func (m *model) deleteBatchTargetFailed(index int, target deleteTarget, err error) tea.Cmd {
	delete(m.deleteBatch.InFlight, index)
	reason := awserror.Format(err)
	m.deleteBatch.Failures = append(m.deleteBatch.Failures, deleteFailure{Target: target, Reason: reason})
	if m.deleteBatch.IgnoreFurtherErrors {
		return m.launchNextDeleteChunk()
	}
	if m.deleteBatch.Status != deleteBatchPaused {
		m.deleteBatch.Status = deleteBatchPaused
		m.deleteBatch.FailedIndex = index
		m.deleteBatch.LastError = reason
		m.overlay = overlayDeleteError
		m.deleteError.open(m.deleteBatch.IgnoreFurtherErrors)
		m.propagateSize()
	}
	m.spinnerActive = len(m.deleteBatch.InFlight) > 0
	return nil
}

func (m *model) resolveDeleteBatchFailure(decision deleteFailureDecision, ignoreFurtherErrors bool) tea.Cmd {
	if m.deleteBatch.Status != deleteBatchPaused {
		return nil
	}
	m.deleteBatch.IgnoreFurtherErrors = ignoreFurtherErrors
	m.closeOverlay()
	switch decision {
	case deleteFailureAbort:
		m.deleteBatch.Status = deleteBatchAborted
		m.deleteBatch.AbortedWithInflightDeletes = len(m.deleteBatch.InFlight) > 0
		m.spinnerActive = len(m.deleteBatch.InFlight) > 0
		m.status = fmt.Sprintf("delete batch aborted after %d/%d succeeded", len(m.deleteBatch.Completed), len(m.deleteBatch.Targets))
		return nil
	case deleteFailureRetry:
		index := m.deleteBatch.FailedIndex
		m.deleteBatch.FailedIndex = -1
		m.deleteBatch.LastError = ""
		m.deleteBatch.Status = deleteBatchRunning
		m.spinnerActive = true
		return tea.Batch(m.spinner.Tick, m.launchDeleteTarget(index))
	default:
		m.deleteBatch.FailedIndex = -1
		m.deleteBatch.LastError = ""
		m.deleteBatch.Status = deleteBatchRunning
		m.spinnerActive = true
		return tea.Batch(m.spinner.Tick, m.launchNextDeleteChunk())
	}
}

func (m *model) finishDeleteBatch() tea.Cmd {
	m.deleteBatch.Status = deleteBatchCompleted
	m.deleteBatch.CompletedRefreshStarted = true
	m.spinnerActive = false
	total := len(m.deleteBatch.Targets)
	failed := len(m.deleteBatch.Failures)
	if failed > 0 {
		m.status = fmt.Sprintf("deleted %d/%d resource(s); %d failed", total-failed, total, failed)
	} else {
		m.status = fmt.Sprintf("deleted %d resource(s)", total)
	}
	m.resourceList.clearMarks(m)
	return m.reloadResourceList()
}

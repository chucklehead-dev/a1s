package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
)

// The delete-batch machinery lives in internal/app/mutate; these aliases keep
// the package-local names while the remaining cluster files migrate.
type deleteBatchStatus = mutate.DeleteBatchStatus

const (
	deleteBatchNone       = mutate.DeleteBatchNone
	deleteBatchConfirming = mutate.DeleteBatchConfirming
	deleteBatchRunning    = mutate.DeleteBatchRunning
	deleteBatchPaused     = mutate.DeleteBatchPaused
	deleteBatchCompleted  = mutate.DeleteBatchCompleted
	deleteBatchAborted    = mutate.DeleteBatchAborted
)

type deleteTarget = mutate.DeleteTarget

type deleteFailure = mutate.DeleteFailure

type deleteBatchState = mutate.DeleteBatchState

type deleteBatchStartedMsg = mutate.DeleteBatchStartedMsg

type deleteBatchDoneMsg = mutate.DeleteBatchDoneMsg

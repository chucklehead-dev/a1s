package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
)

// The write-path commands live in internal/app/mutate. These aliases keep
// call sites short while the cluster migrates.
var (
	createResourceCmd           = mutate.CreateResourceCmd
	updateResourceCmd           = mutate.UpdateResourceCmd
	newIdempotencyToken         = mutate.NewIdempotencyToken
	awaitMutationCmd            = mutate.AwaitMutationCmd
	loadCreateSchemaCmd         = mutate.LoadCreateSchemaCmd
	loadEditCmd                 = mutate.LoadEditCmd
	editResourceCmd             = mutate.EditorCmd
	deleteBatchStartCmd         = mutate.DeleteBatchStartCmd
	awaitDeleteBatchMutationCmd = mutate.AwaitDeleteBatchMutationCmd
	removeIfTemp                = mutate.RemoveIfTemp
)

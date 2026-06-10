package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// Resource write-path commands: create/update submission, the completion
// waiter, and the edit/create document loaders.

// ---- resource creation & deletion ------------------------------------------

// createResourceCmd issues CreateResource for an already-validated desired-state
// JSON and, on success, returns mutationStartedMsg to arm the completion waiter.
// gen/scopeKey/typeName attribute the result for stale-guarding. A synchronous
// failure is the discriminated mutationStartErrMsg (so the create form can stay
// editable) rather than the generic errMsg.
func createResourceCmd(mut resourceMutator, gen int, typeName, scopeKey, desiredState, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, id, err := mut.CreateResource(ctx, typeName, desiredState)
		if err != nil {
			return mutationStartErrMsg{op: mutationCreate, gen: gen, scopeKey: scopeKey, typeName: typeName, err: err, sourcePath: sourcePath}
		}
		return mutationStartedMsg{op: mutationCreate, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: id, token: token, sourcePath: sourcePath}
	}
}

// updateResourceCmd issues UpdateResource with an already-computed RFC-6902 patch
// document and, on success, returns mutationStartedMsg to arm the completion
// waiter. Mirrors createResourceCmd: gen/scopeKey/typeName attribute the result,
// sourcePath carries the edit temp file so an async failure can reopen the same
// document, and a synchronous failure is the discriminated mutationStartErrMsg.
func updateResourceCmd(mut resourceMutator, gen int, typeName, scopeKey, identifier, patchDocument, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, err := mut.UpdateResource(ctx, typeName, identifier, patchDocument)
		if err != nil {
			return mutationStartErrMsg{op: mutationUpdate, gen: gen, scopeKey: scopeKey, typeName: typeName, err: err, sourcePath: sourcePath}
		}
		return mutationStartedMsg{op: mutationUpdate, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: identifier, token: token, sourcePath: sourcePath}
	}
}

// newIdempotencyToken returns a random hex token for a CloudControl ClientToken
// (idempotency key). 16 random bytes → 32 hex chars, well within the 128-char
// limit; crypto/rand failure (effectively never) falls back to a fixed token,
// which still keeps a single submit's SDK retries idempotent.
func newIdempotencyToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "a1s-update-token"
	}
	return hex.EncodeToString(b[:])
}

// awaitMutationCmd blocks on the ResourceRequestSuccessWaiter until the request
// reaches a terminal state or mutationWaitTimeout elapses, then reports
// mutationDoneMsg (err nil on SUCCESS). It blocks in its own tea.Cmd goroutine,
// which bubbletea v2 panic-recovers — no manual recover needed.
func awaitMutationCmd(w mutationWaiter, op mutationOp, gen int, typeName, scopeKey, identifier, token, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), mutationWaitTimeout)
		defer cancel()
		err := w.Wait(ctx, token, mutationWaitTimeout)
		return mutationDoneMsg{op: op, gen: gen, scopeKey: scopeKey, typeName: typeName, identifier: identifier, err: err, sourcePath: sourcePath}
	}
}

// loadCreateSchemaCmd fetches a type's description (through the persistent type
// cache) so the create flow can build a skeleton, run full validation, and gate
// NON_PROVISIONABLE types. scopeKey + typeName self-identify it (no gen — the
// description is a pure function of scope/type). An unavailable description yields
// an empty schema + empty provisioning (create proceeds free-form, no gate). It is
// also reused as the silent list-entry pre-warm: with no create pending, the
// handler just caches the result.
func loadCreateSchemaCmd(describer schemaDescriber, cache *typecache.Cache, typeName, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		desc, err := browse.FetchTypeInfo(ctx, cache, describer, typeName)
		if err != nil {
			// non-fatal: free-form skeleton + syntax-only validation, no gate.
			return createSchemaLoadedMsg{scopeKey: scopeKey, typeName: typeName}
		}
		return createSchemaLoadedMsg{scopeKey: scopeKey, typeName: typeName, schema: desc.Schema, provisioning: desc.ProvisioningType}
	}
}

// loadEditCmd gathers everything the edit flow needs to open $EDITOR: the resource
// type's description (schema + provisioning, via the persistent cache) AND the
// FRESH current state of the resource (a one-shot GetResource through the priority
// detail getter, so the patch baseline and the diff "before" reflect live state,
// not a possibly-stale cached detail). The current-state fetch is the load-bearing
// one (it errors the edit); a type-info failure is non-fatal (empty schema, no
// IMMUTABLE warning). scopeKey + typeName + identifier identify the live edit
// session for stale-guarding.
func loadEditCmd(getter fetch.DetailGetter, describer schemaDescriber, cache *typecache.Cache, typeName, identifier, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		desc, _ := browse.FetchTypeInfo(ctx, cache, describer, typeName)
		current, err := getter.GetDetail(ctx, typeName, identifier)
		if err != nil {
			return editReadyMsg{scopeKey: scopeKey, typeName: typeName, identifier: identifier, err: err}
		}
		return editReadyMsg{
			scopeKey:     scopeKey,
			typeName:     typeName,
			identifier:   identifier,
			current:      current,
			schema:       desc.Schema,
			provisioning: desc.ProvisioningType,
		}
	}
}

// editResourceCmd suspends the TUI and opens path in $EDITOR via tea.ExecProcess
// (the k9s-style edit flow), returning editorClosedMsg when the editor exits.
func editResourceCmd(path string) tea.Cmd {
	return tea.ExecProcess(editbuf.Command(path), func(err error) tea.Msg {
		return editorClosedMsg{path: path, err: err}
	})
}

// The pure JSON/YAML property helpers (parseProps, parsePropsKeys, lookupKey,
// scalarString, topLevelKeys, propertiesToYAML, parseSchemaProperties) now live
// in internal/props.

package mutate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// WaitTimeout bounds one ResourceRequestSuccessWaiter poll (the async tail of
// a create/update/delete). Single AWS calls use browse.CallTimeout.
const WaitTimeout = 5 * time.Minute

// Resource write-path commands: create/update submission, the completion
// waiter, the edit/create document loaders, and the per-target delete cmds.

// CreateResourceCmd issues CreateResource for an already-validated
// desired-state JSON and, on success, returns MutationStartedMsg to arm the
// completion waiter. Gen/ScopeKey/TypeName attribute the result for
// stale-guarding. A synchronous failure is the discriminated
// MutationStartErrMsg (so the create form can stay editable) rather than a
// generic error.
func CreateResourceCmd(mut awsclient.ResourceMutator, gen int, typeName, scopeKey, desiredState, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		token, id, err := mut.CreateResource(ctx, typeName, desiredState)
		if err != nil {
			return MutationStartErrMsg{Op: MutationCreate, Gen: gen, ScopeKey: scopeKey, TypeName: typeName, Err: err, SourcePath: sourcePath}
		}
		return MutationStartedMsg{Op: MutationCreate, Gen: gen, ScopeKey: scopeKey, TypeName: typeName, Identifier: id, Token: token, SourcePath: sourcePath}
	}
}

// UpdateResourceCmd issues UpdateResource with an already-computed RFC-6902
// patch document and, on success, returns MutationStartedMsg to arm the
// completion waiter. Mirrors CreateResourceCmd: Gen/ScopeKey/TypeName
// attribute the result, SourcePath carries the edit temp file so an async
// failure can reopen the same document, and a synchronous failure is the
// discriminated MutationStartErrMsg.
func UpdateResourceCmd(mut awsclient.ResourceMutator, gen int, typeName, scopeKey, identifier, patchDocument, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		token, err := mut.UpdateResource(ctx, typeName, identifier, patchDocument)
		if err != nil {
			return MutationStartErrMsg{Op: MutationUpdate, Gen: gen, ScopeKey: scopeKey, TypeName: typeName, Err: err, SourcePath: sourcePath}
		}
		return MutationStartedMsg{Op: MutationUpdate, Gen: gen, ScopeKey: scopeKey, TypeName: typeName, Identifier: identifier, Token: token, SourcePath: sourcePath}
	}
}

// NewIdempotencyToken returns a random hex token for a CloudControl
// ClientToken (idempotency key). 16 random bytes → 32 hex chars, well within
// the 128-char limit; crypto/rand failure (effectively never) falls back to a
// fixed token, which still keeps a single submit's SDK retries idempotent.
func NewIdempotencyToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "a1s-update-token"
	}
	return hex.EncodeToString(b[:])
}

// AwaitMutationCmd blocks on the ResourceRequestSuccessWaiter until the
// request reaches a terminal state or WaitTimeout elapses, then reports
// MutationDoneMsg (Err nil on SUCCESS). It blocks in its own tea.Cmd
// goroutine, which bubbletea v2 panic-recovers — no manual recover needed.
func AwaitMutationCmd(w awsclient.MutationWaiter, op MutationOp, gen int, typeName, scopeKey, identifier, token, sourcePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), WaitTimeout)
		defer cancel()
		err := w.Wait(ctx, token, WaitTimeout)
		return MutationDoneMsg{Op: op, Gen: gen, ScopeKey: scopeKey, TypeName: typeName, Identifier: identifier, Err: err, SourcePath: sourcePath}
	}
}

// LoadCreateSchemaCmd fetches a type's description (through the persistent
// type cache) so the create flow can build a skeleton, run full validation,
// and gate NON_PROVISIONABLE types. ScopeKey + TypeName self-identify it (no
// gen — the description is a pure function of scope/type). An unavailable
// description yields an empty schema + empty provisioning (create proceeds
// free-form, no gate). It is also reused as the silent list-entry pre-warm:
// with no create pending, the handler just caches the result.
func LoadCreateSchemaCmd(describer awsclient.SchemaDescriber, cache *typecache.Cache, typeName, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		desc, err := browse.FetchTypeInfo(ctx, cache, describer, typeName)
		if err != nil {
			// non-fatal: free-form skeleton + syntax-only validation, no gate.
			return CreateSchemaLoadedMsg{ScopeKey: scopeKey, TypeName: typeName}
		}
		return CreateSchemaLoadedMsg{ScopeKey: scopeKey, TypeName: typeName, Schema: desc.Schema, Provisioning: desc.ProvisioningType}
	}
}

// LoadEditCmd gathers everything the edit flow needs to open $EDITOR: the
// resource type's description (schema + provisioning, via the persistent
// cache) AND the FRESH current state of the resource (a one-shot GetResource
// through the priority detail getter, so the patch baseline and the diff
// "before" reflect live state, not a possibly-stale cached detail). The
// current-state fetch is the load-bearing one (it errors the edit); a
// type-info failure is non-fatal (empty schema, no IMMUTABLE warning).
// ScopeKey + TypeName + Identifier identify the live edit session for
// stale-guarding.
func LoadEditCmd(getter fetch.DetailGetter, describer awsclient.SchemaDescriber, cache *typecache.Cache, typeName, identifier, scopeKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		desc, _ := browse.FetchTypeInfo(ctx, cache, describer, typeName)
		current, err := getter.GetDetail(ctx, typeName, identifier)
		if err != nil {
			return EditReadyMsg{ScopeKey: scopeKey, TypeName: typeName, Identifier: identifier, Err: err}
		}
		return EditReadyMsg{
			ScopeKey:     scopeKey,
			TypeName:     typeName,
			Identifier:   identifier,
			Current:      current,
			Schema:       desc.Schema,
			Provisioning: desc.ProvisioningType,
		}
	}
}

// EditorCmd suspends the TUI and opens path in $EDITOR via tea.ExecProcess
// (the k9s-style edit flow), returning EditorClosedMsg when the editor exits.
// The package owns both ends of the round-trip: this command and the message
// its handler consumes.
func EditorCmd(path string) tea.Cmd {
	return tea.ExecProcess(editbuf.Command(path), func(err error) tea.Msg {
		return EditorClosedMsg{Path: path, Err: err}
	})
}

// DeleteBatchStartCmd issues one target's DeleteResource and reports the
// progress token (or the synchronous error) attributed to the live batch.
func DeleteBatchStartCmd(mut awsclient.ResourceMutator, batchID, gen, index int, target DeleteTarget) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		token, err := mut.DeleteResource(ctx, target.TypeName, target.Ref.Identifier)
		return DeleteBatchStartedMsg{BatchID: batchID, Gen: gen, Index: index, Target: target, Token: token, Err: err}
	}
}

// TagBatchStartCmd runs one tag-batch target: fetch the row's FRESH current
// state through its origin scope's priority getter, build the RFC 6902 tag
// patch against it, and issue UpdateResource through the same scope's
// mutator. A row already satisfying the spec yields an empty patch and
// reports started with an empty token — the no-waiter success path — so
// re-running a batch is idempotent. Results reuse the shared batch message
// (DeleteBatchStartedMsg) and its BatchID/Gen/Index stale-guards.
func TagBatchStartCmd(getter fetch.DetailGetter, mut awsclient.ResourceMutator, batchID, gen, index int, target DeleteTarget, spec TagSpec) tea.Cmd {
	return func() tea.Msg {
		started := func(token string, err error) DeleteBatchStartedMsg {
			return DeleteBatchStartedMsg{BatchID: batchID, Gen: gen, Index: index, Target: target, Token: token, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), browse.CallTimeout)
		defer cancel()
		current, err := getter.GetDetail(ctx, target.TypeName, target.Ref.Identifier)
		if err != nil {
			return started("", err)
		}
		patch, err := BuildTagPatch(current, spec)
		if err != nil {
			return started("", err)
		}
		if patch == "" {
			return started("", nil) // already in the desired state
		}
		token, err := mut.UpdateResource(ctx, target.TypeName, target.Ref.Identifier, patch)
		return started(token, err)
	}
}

// AwaitDeleteBatchMutationCmd blocks on one delete's waiter and reports its
// terminal outcome attributed to the live batch.
func AwaitDeleteBatchMutationCmd(w awsclient.MutationWaiter, batchID, gen, index int, target DeleteTarget, token string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), WaitTimeout)
		defer cancel()
		err := w.Wait(ctx, token, WaitTimeout)
		return DeleteBatchDoneMsg{BatchID: batchID, Gen: gen, Index: index, Target: target, Err: err}
	}
}

// RemoveIfTemp best-effort deletes a create/edit temp file by path, guarding
// against an empty path and anything that isn't one of our a1s-create-*.yaml
// / a1s-edit-*.yaml temp files (so a stale/foreign path can never delete an
// unrelated file). Exported while the write flows still live in cmd/a1s;
// unexported once they finish migrating.
func RemoveIfTemp(path string) {
	if path == "" {
		return
	}
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "a1s-create-") && !strings.HasPrefix(base, "a1s-edit-") {
		return
	}
	os.Remove(path)
}

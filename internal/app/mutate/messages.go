// Package mutate owns the resource write paths: create/edit-in-$EDITOR,
// save/export, and the delete batch, plus their confirmation overlays. The
// root model in cmd/a1s supplies app-level effects through the Host facade
// (see host.go); async results flow through the messages here, guarded by the
// same Snapshot-based staleness seam the browse cluster uses.
package mutate

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

// MutationOp discriminates the write operations in the shared create/update
// async flow, driving status text and post-success behaviour. (Deletes do not
// flow through here: they run on the delete-batch machinery.)
type MutationOp int

const (
	MutationCreate MutationOp = iota
	MutationUpdate
)

func (o MutationOp) Verb() string {
	if o == MutationUpdate {
		return "update"
	}
	return "create"
}

// CreateSchemaLoadedMsg delivers a resource type's description (schema +
// provisioning type) so the create flow can build a YAML skeleton, validate
// the document, and gate NON_PROVISIONABLE types. It carries no gen — the
// description is a pure function of (scope, type) — and self-identifies by
// ScopeKey + TypeName for stale-guarding. Schema/Provisioning are empty when
// the type's description was unavailable (create still proceeds with a
// free-form skeleton and syntax-only validation, and no provisioning gate).
// It is also the silent list-entry pre-warm message: with no create pending
// its handler just populates the in-session + persistent caches.
type CreateSchemaLoadedMsg struct {
	ScopeKey     string
	TypeName     string
	Schema       string
	Provisioning string
}

// EditReadyMsg delivers everything the edit flow needs to open $EDITOR: the
// resource's FRESH current-state JSON (the patch baseline + diff "before")
// plus the type's schema and provisioning type. It self-identifies by
// ScopeKey + TypeName + Identifier, matched against the live edit session to
// drop a stale load. Err is set when the current-state GetResource failed
// (the edit is abandoned); an empty Schema/Provisioning just means no
// validation/IMMUTABLE warning.
type EditReadyMsg struct {
	ScopeKey     string
	TypeName     string
	Identifier   string
	Current      string
	Schema       string
	Provisioning string
	Err          error
}

// EditorClosedMsg is delivered when the external $EDITOR launched for a
// create/edit exits (via tea.ExecProcess). Path is the temp file that was
// edited; Err is any launch/run failure. The handler re-reads Path,
// validates, and either reopens the editor (errors annotated in-file) or
// opens the submit confirmation. It is matched against the live session's
// path to drop a stale close.
type EditorClosedMsg struct {
	Path string
	Err  error
}

// MutationStartedMsg reports that the initial CreateResource/UpdateResource
// call succeeded and returned a RequestToken. Gen + ScopeKey + TypeName
// attribute it to the browse generation/scope at submit time so a
// navigation-away drops it. Token is empty only if the service returned no
// progress token (then the handler treats the mutation as already done).
// SourcePath is the create/edit temp file, kept so an async failure can
// reopen the right document.
type MutationStartedMsg struct {
	Op         MutationOp
	Gen        int
	ScopeKey   string
	TypeName   string
	Identifier string
	Token      string
	SourcePath string
}

// MutationStartErrMsg reports a SYNCHRONOUS failure of the CreateResource/
// UpdateResource call itself (bad payload, AccessDenied, …). When the session
// is still current the document reopens with the error annotated; otherwise
// the shared error modal surfaces it.
type MutationStartErrMsg struct {
	Op         MutationOp
	Gen        int
	ScopeKey   string
	TypeName   string
	Err        error
	SourcePath string
}

// MutationDoneMsg reports the terminal outcome of the
// ResourceRequestSuccessWaiter poll: Err == nil on SUCCESS, non-nil on FAILED
// or waiter timeout. Same discriminators as MutationStartedMsg; dropped if
// the browse generation/scope changed while the waiter was blocking.
// SourcePath carries the create temp file through so the handler can reopen
// it on failure (and clean it up otherwise).
type MutationDoneMsg struct {
	Op         MutationOp
	Gen        int
	ScopeKey   string
	TypeName   string
	Identifier string
	Err        error
	SourcePath string
}

// DeleteTarget identifies one resource in a delete batch, with the display
// labels the confirmation table and failure overlay render.
type DeleteTarget struct {
	Ref          browse.Ref
	TypeName     string
	ContextAlias string
	Identity     string
	Region       string
}

// DeleteBatchStartedMsg reports one target's DeleteResource call returning:
// a progress token on success (arming the per-target waiter), or Err.
// BatchID + Gen + Index attribute it to the live batch for stale-guarding.
type DeleteBatchStartedMsg struct {
	BatchID int
	Gen     int
	Index   int
	Target  DeleteTarget
	Token   string
	Err     error
}

// DeleteBatchDoneMsg reports one target's terminal waiter outcome (Err nil on
// SUCCESS). Same discriminators as DeleteBatchStartedMsg.
type DeleteBatchDoneMsg struct {
	BatchID int
	Gen     int
	Index   int
	Target  DeleteTarget
	Err     error
}

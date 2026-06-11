package mutate

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// Session carries the mutate cluster's construction-stable dependencies and
// its session cache. Delete/BulkWarnings are resolved snapshots taken at
// construction — nothing writes those config sections at runtime.
type Session struct {
	// Types is the persistent type-description cache — the SAME pointer as
	// the model's typeStore (the model owns its lifecycle, like
	// browse.Session.Fetch).
	Types        *typecache.Cache
	Delete       config.DeleteConfig
	BulkWarnings config.BulkWarningConfig

	// SchemaCache caches a resource type's description per
	// browse.SchemaKeyFor(scope, type): the raw schema JSON (for full
	// validation), its parsed top-level subset (for the skeleton + CFN
	// checks), and the provisioning type (NON_PROVISIONABLE gate / IMMUTABLE
	// edit warning). Backed by the persistent Types cache.
	SchemaCache map[string]SchemaEntry
}

// SchemaEntry is one cached type description (see Session.SchemaCache).
type SchemaEntry struct {
	Raw          string
	Parsed       props.CreateSchema
	Provisioning string
}

// CreateSession holds the transient state of one create-in-$EDITOR flow. It
// persists across editor reopens (validation/submit errors annotate the file
// and relaunch) until the create is submitted or cancelled. The zero value
// means "no create in progress".
type CreateSession struct {
	Active      bool // a create flow is in progress
	Pending     bool // waiting on the schema load before the first editor launch
	TypeName    string
	TargetScope browse.Scope
	ScopeKey    string
	Path        string // temp file being edited (removed on every terminal path)
	Schema      string // raw CFN schema (may be empty)
	Parsed      props.CreateSchema
	Desired     string // validated JSON DesiredState, set before the submit confirm
	LastHash    string // hash of the user body after the last errored reopen
}

// Scope resolves the create's target scope, decoding the recorded scope key
// when the explicit target is empty, with the given fallback.
func (s CreateSession) Scope(fallback browse.Scope) browse.Scope {
	scope := s.TargetScope
	if scope.Empty() && s.ScopeKey != "" {
		scope = browse.ScopeFromCacheKey(s.ScopeKey)
	}
	return scope.WithFallback(fallback)
}

// EditSession holds the transient state of one edit-in-$EDITOR (update)
// flow, parallel to CreateSession. It additionally carries the resource
// identifier, the fetched current-state JSON (the patch baseline + diff
// "before"), the provisioning type (for the IMMUTABLE warning), and the
// computed RFC-6902 patch. It persists across editor reopens until the
// update is submitted or cancelled.
type EditSession struct {
	Active       bool // an edit flow is in progress
	Pending      bool // waiting on the current-state + schema load before the first editor launch
	TypeName     string
	Ref          browse.Ref
	ScopeKey     string
	Identifier   string
	Path         string // temp file being edited (removed on every terminal path)
	Schema       string // raw CFN schema (may be empty)
	Parsed       props.CreateSchema
	Provisioning string // CFN ProvisioningType (IMMUTABLE → delete+recreate warning)
	Current      string // current-state JSON: patch baseline + diff "before"
	Desired      string // validated desired-state JSON, set before the submit confirm
	Patch        string // computed RFC-6902 patch, set before the submit confirm
	LastHash     string // hash of the user body after the last (re)presented content
}

// ResourceRef resolves the edit's target row identity, filling the
// identifier and decoding the recorded scope key when needed, with the given
// scope fallback.
func (s EditSession) ResourceRef(fallback browse.Scope) browse.Ref {
	ref := s.Ref
	if ref.Identifier == "" {
		ref.Identifier = s.Identifier
	}
	if ref.Scope.Empty() && s.ScopeKey != "" {
		ref.Scope = browse.ScopeFromCacheKey(s.ScopeKey)
	}
	return ref.WithScopeFallback(fallback)
}

// DeleteBatchStatus tracks the delete batch's lifecycle.
type DeleteBatchStatus int

const (
	DeleteBatchNone DeleteBatchStatus = iota
	DeleteBatchConfirming
	DeleteBatchRunning
	DeleteBatchPaused
	DeleteBatchCompleted
	DeleteBatchAborted
)

// BatchOp discriminates what a row batch submits per target. The delete
// batch machinery (chunked launch, pause-on-error, stale-guards) is the
// shared row-batch engine: the bulk tag editor runs on it with Op=BatchTag,
// submitting one UpdateResource tag patch per row instead of a delete. Only
// the per-target command, the status verbs, and the post-batch refresh
// differ.
type BatchOp int

const (
	BatchDelete BatchOp = iota
	BatchTag
)

// Verbing/Verbed are the batch's status verbs ("deleting"/"deleted",
// "tagging"/"tagged").
func (o BatchOp) Verbing() string {
	if o == BatchTag {
		return "tagging"
	}
	return "deleting"
}

func (o BatchOp) Verbed() string {
	if o == BatchTag {
		return "tagged"
	}
	return "deleted"
}

// Noun names the batch kind in summaries ("delete batch aborted …").
func (o BatchOp) Noun() string {
	if o == BatchTag {
		return "tag"
	}
	return "delete"
}

// DeleteFailure records one target's terminal failure for the paused-batch
// decision overlay.
type DeleteFailure struct {
	Target DeleteTarget
	Reason string
}

// DeleteBatchState is the chunked row batch's full state machine (see
// BatchOp: deletes and bulk tag updates share it).
type DeleteBatchState struct {
	ID                         int
	Op                         BatchOp
	Tag                        TagSpec // the tag edit, when Op == BatchTag
	Targets                    []DeleteTarget
	Status                     DeleteBatchStatus
	IgnoreFurtherErrors        bool
	ChunkSize                  int
	Next                       int
	InFlight                   map[int]DeleteTarget
	Completed                  map[int]struct{}
	Failures                   []DeleteFailure
	FailedIndex                int
	LastError                  string
	CompletedRefreshStarted    bool
	AbortedWithInflightDeletes bool
}

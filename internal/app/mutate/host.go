package mutate

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// Overlay identifies the mutate cluster's overlay surfaces; the Host maps
// them onto the app-level overlay enum (which stays in cmd/a1s).
type Overlay int

const (
	OverlayNone Overlay = iota
	OverlayConfirm
	OverlayCreateTarget
	OverlayDeleteError
	OverlaySaveExport
	OverlayPrefetchWarning
	OverlayTagEditor
)

// BodySurface classifies the active body for target resolution: the write
// flows behave differently on the list vs the open detail view.
type BodySurface int

const (
	BodyList BodySurface = iota
	BodyDetail
	BodyOther
)

// ErrorField is one labelled line in the error modal's body.
type ErrorField struct {
	Label string
	Value string
}

// Host is the root model's facade for the mutate cluster, implemented by
// *model in cmd/a1s (see mutate_host.go). It EMBEDS browse.Host — mutate
// drives the browse component (marks, export rows, detail refresh), whose
// methods take a browse.Host, and shares its Snapshot/Session/effect seams.
// Every method runs on the Update goroutine; implementations are one-line
// delegations (growth beyond that is facade leak — see docs/ARCHITECTURE.md).
type Host interface {
	browse.Host

	// Browse is the sibling browse component (list rows, marks, detail).
	Browse() *browse.Component

	// Per-scope write-path resolvers, mirroring browse.Host.DetailRequest:
	// a RegionScope resolves through its runtime, an empty scope falls back
	// to the active-browse ladder, a GroupScope is an error (rows carry
	// their member scope).
	Mutator(scope browse.Scope) (awsclient.ResourceMutator, error)
	MutationWaiter(scope browse.Scope) (awsclient.MutationWaiter, error)
	SchemaDescriberFor(scope browse.Scope) (awsclient.SchemaDescriber, error)
	PriorityDetailGetter(scope browse.Scope) (fetch.DetailGetter, error)

	// OpenOverlay flips the app overlay enum to the mapped surface and
	// re-propagates sizes; CloseOverlay is the shared teardown (overlay
	// none + spinner off + sizes).
	OpenOverlay(o Overlay)
	CloseOverlay()
	// BodySurface classifies the active body screen.
	BodySurface() BodySurface
	// ActiveRef is the identifier a list-or-detail action targets: the open
	// detail resource on the detail screen, else the selected list row.
	ActiveRef() browse.Ref
	// GroupMembers lists the active group's member scopes, in member order
	// (empty outside group browsing).
	GroupMembers() []browse.Scope
	// GroupOrigin labels a GROUP MEMBER scope's provenance (no active-session
	// fallback, unlike Origin — collapsing the two is a recorded follow-up).
	GroupOrigin(scope browse.Scope) browse.Origin
	// SpinnerView renders the live spinner glyph (export progress modal).
	SpinnerView() string

	// ShowError surfaces err in the shared error modal: a custom title, the
	// standard operation/type/scope fields, and any extra labelled fields.
	ShowError(title, operation, typeName string, scope browse.Scope, err error, fields ...ErrorField)
}

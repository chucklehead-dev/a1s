package browse

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// Surface identifies the browse body surfaces the cluster can navigate
// between. Overlay open/close stays app-side (the overlay enum is app-level).
type Surface int

const (
	SurfaceList Surface = iota
	SurfaceDetail
)

// Origin labels one row's provenance for display: which member context it
// came from, under which credential identity, in which account and region.
// Single-scope browses get a zero Origin (no synthetic columns shown).
type Origin struct {
	Context   string
	Identity  string
	AccountID string
	Region    string
}

// Host is the root model's facade for the browse cluster, implemented by
// *model in cmd/a1s (see browse_host.go). Every method runs on the Update
// goroutine. Reads are cheap and side-effect-free unless documented; the
// navigation/mutation methods encapsulate the app-level state flips
// (screen/overlay enums, spinner, status, config persistence) the cluster
// must not own.
type Host interface {
	// Snapshot is the live browse context for stale-guarding and stamping.
	Snapshot() Snapshot
	// Session is the cluster's construction-stable deps + session caches.
	Session() *Session

	// Lister resolves the active-browse ListResources client.
	Lister() awsclient.ResourceLister
	// SchemaDescriber resolves the active-browse DescribeType client
	// (group-readable: a group browse serves it from its primary member).
	SchemaDescriber() awsclient.SchemaDescriber
	// DetailRequest builds the fetcher request for one row's detail,
	// resolving the row-scoped getter and rate key.
	DetailRequest(ref Ref, priority bool) (fetch.DetailRequest, error)
	// Origin labels a row scope's provenance for display.
	Origin(scope Scope) Origin
	// GroupListingErrors is the count of member listing failures in the
	// current group browse (0 outside group browsing).
	GroupListingErrors() int

	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// Navigate flips the body to the given browse surface, clears the status
	// line, and re-propagates sizes.
	Navigate(surface Surface)
	// GoBack performs the app-level esc step (close overlay / step back).
	GoBack() tea.Cmd
	// ApplyColumns commits a column selection: live table columns, persisted
	// per-type choice, prefetch reclassification, row rebuild, picker close.
	ApplyColumns(cols []string) tea.Cmd
	// SaveSort persists the list's local sort ("Column:asc"/"Column:desc",
	// "" for arrival order) into the active type's view definition.
	SaveSort(sort string)
	// Reload re-pages the current (scope, type) from page 1.
	Reload() tea.Cmd
	// ReportAWSError surfaces err in the shared error modal with the
	// standard resource fields (operation, type, scope, identifier).
	ReportAWSError(operation string, scope Scope, identifier string, err error)
}

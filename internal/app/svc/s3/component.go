// Package s3 is the S3 prefix-aware object browser cluster (service-wave slice
// 2). Drilling `enter` on an AWS::S3::Bucket row opens the object browser: a
// prefix-scoped ListObjectsV2 table (CommonPrefixes folders pinned above
// objects), breadcrumbs derived from a prefix stack, and the object row
// actions — props (y), open/view (o), presigned-URL copy (Y), new-via-$EDITOR
// (+), upload (U), batch delete (ctrl+d), export (ctrl+s), and `/` filter.
//
// Built to the carve conventions like internal/app/{streams,sessions,invoke}: a
// small compile-asserted Host facade for app-effect writes, exported Component
// methods for shell reads, and async results stale-guarded inside the package on
// the browser's own generation (Gen). The S3 client resolves app-side at open
// time through the row's origin scope; the cluster holds only the resolved
// awsclient.S3Client interface, never *awsSession.
package s3

import (
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/viewport"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the only resource type carrying the S3 browser drill action.
const TargetTypeName = "AWS::S3::Bucket"

// Delimiter is the prefix delimiter that turns flat keys into a folder tree.
const Delimiter = "/"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Browser BrowserScreen
	View    ObjectView
	Prompt  WritePrompt

	// client is the resolved origin-scope S3 client for the open browser, set on
	// OpenBrowser and read by the command factories. The cluster never holds
	// *awsSession — only this resolved interface.
	client awsclient.S3Client
}

// Session carries the cluster's construction-stable dependencies. Keys/Styles
// are value copies refreshed through the applyStyles funnel; MaxViewBytes is the
// resolved object-view size cap (config s3.maxViewBytes).
type Session struct {
	Keys         keys.Map
	Styles       theme.Styles
	MaxViewBytes int64
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys         keys.Map
	Styles       theme.Styles
	MaxViewBytes int64
}

// New constructs a Component with zero-value browser/view state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles, MaxViewBytes: o.MaxViewBytes},
		Browser: newBrowserScreen(),
		View:    newObjectView(),
		Prompt:  WritePrompt{styles: o.Styles},
	}
}

// ApplyStyles refreshes the cluster's Styles copy (the applyStyles funnel calls
// this on a scope-accent change). Keys are rebind-stable, so they are not
// touched here.
func (c *Component) ApplyStyles(s theme.Styles) {
	c.Session.Styles = s
}

// newObjectView returns a zero-value object viewer with a fresh viewport.
func newObjectView() ObjectView {
	return ObjectView{vp: viewport.New()}
}

// newBrowserScreen returns a zero-value browser with a fresh focused table.
func newBrowserScreen() BrowserScreen {
	t := table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles()))
	return BrowserScreen{Tbl: t}
}

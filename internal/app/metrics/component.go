package metrics

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// Component bundles the metrics cluster's state, embedded once in the root
// model: the metrics pane screen and the construction-stable Session. It is
// NEW functionality built to the carve conventions (like streams/sessions),
// not carved out of cmd/a1s.
type Component struct {
	Session Session
	Pane    PaneScreen
}

// Session carries the cluster's construction-stable dependencies.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

func New(o Options) Component {
	return Component{
		Pane: NewPaneScreen(),
		Session: Session{
			Keys:   o.Keys,
			Styles: o.Styles,
		},
	}
}

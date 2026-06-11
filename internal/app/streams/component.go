package streams

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// CloudTrail LookupEvents is hard-capped at 2 TPS per account+region; one
// shared limiter paces every LookupEvents caller (the pane's trail source
// and the scope change watch) per credential+region bucket.
const (
	TrailRatePerSecond = 2
	TrailBurst         = 1
)

// Component bundles the streams cluster's state, embedded once in the root
// model: the pane screen, the scope change watch, and the
// construction-stable Session.
type Component struct {
	Session Session
	Pane    PaneScreen
	Watch   Watch
}

// Session carries the cluster's construction-stable dependencies.
// TrailLimiter is the single 2 TPS LookupEvents pacing source — sources are
// handed this pointer, never their own limiter.
type Session struct {
	Keys         keys.Map
	Styles       theme.Styles
	TrailLimiter *fetch.KeyedLimiter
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
			Keys:         o.Keys,
			Styles:       o.Styles,
			TrailLimiter: fetch.NewKeyedLimiter(TrailRatePerSecond, TrailBurst),
		},
	}
}

// LogGroupForType derives the CloudWatch log group a resource row's logs
// live in, and whether the row's type is log-capable at all. This is the
// single source for both the `l` hotkey gate and the group derivation.
func LogGroupForType(typeName, identifier string) (string, bool) {
	switch typeName {
	case "AWS::Logs::LogGroup":
		return identifier, true
	case "AWS::Lambda::Function":
		return "/aws/lambda/" + identifier, true
	}
	return "", false
}

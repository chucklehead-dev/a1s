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

// LogGroupForType derives the CloudWatch log group a resource row's logs live
// in BY NAMING CONVENTION, and whether the row's type is convention-log-capable
// at all. These groups follow a fixed `/aws/<service>/<identifier>` shape and
// are created automatically on first use, so the group is known from the row's
// primary identifier alone — no detail fetch needed. This is the immediate `l`
// hotkey gate and group derivation; LogGroupFromProperties handles the
// config-driven and custom-group cases that need the loaded resource state.
func LogGroupForType(typeName, identifier string) (string, bool) {
	switch typeName {
	case "AWS::Logs::LogGroup":
		return identifier, true
	case "AWS::Lambda::Function":
		return "/aws/lambda/" + identifier, true
	case "AWS::CodeBuild::Project":
		// Auto-created on first build; the strongest convention after Lambda.
		return "/aws/codebuild/" + identifier, true
	case "AWS::EKS::Cluster":
		// Control-plane logs (present when cluster logging is enabled).
		return "/aws/eks/" + identifier + "/cluster", true
	case "AWS::AppSync::GraphQLApi":
		// Request/field logs (present when logging is enabled); identifier is
		// the API ID.
		return "/aws/appsync/apis/" + identifier, true
	}
	return "", false
}

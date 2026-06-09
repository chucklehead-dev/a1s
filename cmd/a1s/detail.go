package main

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// ccDetailGetter is the production fetch.DetailGetter: it calls CloudControl
// GetResource through a region/credential-scoped client. It lives in cmd/a1s
// (not internal/fetch) because it constructs an AWS client; the fetcher only
// sees the DetailGetter interface.
type ccDetailGetter struct{ cc *cloudcontrol.Client }

func (g ccDetailGetter) GetDetail(ctx context.Context, typeName, identifier string) (string, error) {
	out, err := g.cc.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   &typeName,
		Identifier: &identifier,
	})
	if err != nil {
		return "", err
	}
	if out.ResourceDescription == nil || out.ResourceDescription.Properties == nil {
		return "", nil
	}
	return aws.ToString(out.ResourceDescription.Properties), nil
}

// detailResultToMsg maps a streamed fetch.FetchResult onto the UI's
// resourceDetailReadyMsg. It is the single mapping shared by waitForDetail (the
// production waiter) and the drain() test helper, so a new FetchResult field
// can't silently fail to propagate to one of two hand-copied conversions.
func detailResultToMsg(r fetch.FetchResult) resourceDetailReadyMsg {
	return resourceDetailReadyMsg{
		gen:        r.Gen,
		typeName:   r.TypeName,
		scope:      browseScopeFromCacheKey(r.Scope),
		scopeKey:   r.Scope,
		identifier: r.Identifier,
		json:       r.JSON,
		err:        r.Err,
	}
}

// waitForDetail blocks on the next streamed result and delivers it as a
// resourceDetailReadyMsg. Update re-arms it on each delivery so one waiter is
// always pending (the examples/realtime pattern). It lives in cmd/a1s because it
// builds the UI message type; the fetcher only exposes the raw FetchResult.
func waitForDetail(out <-chan fetch.FetchResult) tea.Cmd {
	return func() tea.Msg {
		return detailResultToMsg(<-out)
	}
}

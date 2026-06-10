package main

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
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

package awsclient

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
)

// CCDetailGetter is the production fetch.DetailGetter: it calls CloudControl
// GetResource through a region/credential-scoped client. The fetcher only
// sees the DetailGetter interface.
type CCDetailGetter struct{ CC *cloudcontrol.Client }

func (g CCDetailGetter) GetDetail(ctx context.Context, typeName, identifier string) (string, error) {
	out, err := g.CC.GetResource(ctx, &cloudcontrol.GetResourceInput{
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

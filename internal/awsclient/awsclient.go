package awsclient

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/account"
	accounttypes "github.com/aws/aws-sdk-go-v2/service/account/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/sso"

	"github.com/chucklehead-dev/a1s/internal/typecache"
)

type AccountRole struct {
	AccountID   string
	AccountName string
	RoleName    string
}

type ResourceType struct {
	TypeName string
}

type Region struct {
	Name      string
	OptStatus string
}

type ResourcePage struct {
	IDs       []string
	Props     []string
	NextToken *string
}

type TypeDescription = typecache.Description

type AccountLister interface {
	ListAccountsAndRoles(ctx context.Context, token string) ([]AccountRole, error)
}

type TypeLister interface {
	ListResourceTypes(ctx context.Context) ([]ResourceType, error)
}

type RegionLister interface {
	ListRegions(ctx context.Context) ([]Region, error)
}

type ResourceLister interface {
	ListResources(ctx context.Context, typeName string, nextToken *string, pageSize int) (ResourcePage, error)
}

type SchemaDescriber interface {
	DescribeType(ctx context.Context, typeName string) (TypeDescription, error)
}

type ResourceMutator interface {
	CreateResource(ctx context.Context, typeName, desiredState string) (token, identifier string, err error)
	DeleteResource(ctx context.Context, typeName, identifier string) (token string, err error)
	UpdateResource(ctx context.Context, typeName, identifier, patchDocument string) (token string, err error)
}

type MutationWaiter interface {
	Wait(ctx context.Context, token string, maxWait time.Duration) error
}

type SSOAccountLister struct{ SSO *sso.Client }

func (l SSOAccountLister) ListAccountsAndRoles(ctx context.Context, token string) ([]AccountRole, error) {
	items := make([]AccountRole, 0, 64)
	accountPager := sso.NewListAccountsPaginator(l.SSO, &sso.ListAccountsInput{
		AccessToken: &token,
		MaxResults:  aws.Int32(100),
	})
	for accountPager.HasMorePages() {
		page, err := accountPager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list accounts: %w", err)
		}
		for _, acct := range page.AccountList {
			rolePager := sso.NewListAccountRolesPaginator(l.SSO, &sso.ListAccountRolesInput{
				AccountId:   acct.AccountId,
				AccessToken: &token,
				MaxResults:  aws.Int32(100),
			})
			for rolePager.HasMorePages() {
				roles, err := rolePager.NextPage(ctx)
				if err != nil {
					return nil, fmt.Errorf("list account roles: %w", err)
				}
				for _, role := range roles.RoleList {
					items = append(items, AccountRole{
						AccountID:   aws.ToString(acct.AccountId),
						AccountName: aws.ToString(acct.AccountName),
						RoleName:    aws.ToString(role.RoleName),
					})
				}
			}
		}
	}
	return items, nil
}

type AccountRegionLister struct{ Account *account.Client }

func (l AccountRegionLister) ListRegions(ctx context.Context) ([]Region, error) {
	pager := account.NewListRegionsPaginator(l.Account, &account.ListRegionsInput{
		MaxResults: aws.Int32(50),
		RegionOptStatusContains: []accounttypes.RegionOptStatus{
			accounttypes.RegionOptStatusEnabled,
			accounttypes.RegionOptStatusEnabledByDefault,
		},
	})
	items := make([]Region, 0, 32)
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list regions: %w", err)
		}
		for _, r := range page.Regions {
			name := aws.ToString(r.RegionName)
			if name == "" {
				continue
			}
			items = append(items, Region{Name: name, OptStatus: string(r.RegionOptStatus)})
		}
	}
	slices.SortFunc(items, func(a, b Region) int {
		return strings.Compare(a.Name, b.Name)
	})
	return items, nil
}

type CFNTypeLister struct{ CFN *cloudformation.Client }

func (l CFNTypeLister) ListResourceTypes(ctx context.Context) ([]ResourceType, error) {
	pager := cloudformation.NewListTypesPaginator(l.CFN, &cloudformation.ListTypesInput{
		Type:             cftypes.RegistryTypeResource,
		Visibility:       cftypes.VisibilityPublic,
		DeprecatedStatus: cftypes.DeprecatedStatusLive,
		MaxResults:       aws.Int32(100),
	})
	items := make([]ResourceType, 0, 2048)
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list resource types: %w", err)
		}
		for _, t := range page.TypeSummaries {
			if t.TypeName != nil {
				items = append(items, ResourceType{TypeName: *t.TypeName})
			}
		}
	}
	slices.SortFunc(items, func(a, b ResourceType) int {
		return strings.Compare(a.TypeName, b.TypeName)
	})
	return items, nil
}

type CCResourceLister struct{ CC *cloudcontrol.Client }

func (l CCResourceLister) ListResources(ctx context.Context, typeName string, nextToken *string, pageSize int) (ResourcePage, error) {
	out, err := l.CC.ListResources(ctx, &cloudcontrol.ListResourcesInput{
		TypeName:   &typeName,
		MaxResults: aws.Int32(int32(pageSize)),
		NextToken:  nextToken,
	})
	if err != nil {
		return ResourcePage{}, fmt.Errorf("%s does not support listing or could not be listed: %w", typeName, err)
	}
	page := ResourcePage{
		IDs:       make([]string, 0, len(out.ResourceDescriptions)),
		Props:     make([]string, 0, len(out.ResourceDescriptions)),
		NextToken: out.NextToken,
	}
	for _, rd := range out.ResourceDescriptions {
		page.IDs = append(page.IDs, aws.ToString(rd.Identifier))
		page.Props = append(page.Props, aws.ToString(rd.Properties))
	}
	return page, nil
}

type CFNSchemaDescriber struct{ CFN *cloudformation.Client }

func (l CFNSchemaDescriber) DescribeType(ctx context.Context, typeName string) (TypeDescription, error) {
	out, err := l.CFN.DescribeType(ctx, &cloudformation.DescribeTypeInput{
		Type:     cftypes.RegistryTypeResource,
		TypeName: &typeName,
	})
	if err != nil {
		return TypeDescription{}, err
	}
	return TypeDescription{
		TypeName:         typeName,
		Schema:           aws.ToString(out.Schema),
		ProvisioningType: string(out.ProvisioningType),
	}, nil
}

type CCResourceMutator struct {
	CC                  *cloudcontrol.Client
	NewIdempotencyToken func() string
}

func (m CCResourceMutator) CreateResource(ctx context.Context, typeName, desiredState string) (string, string, error) {
	out, err := m.CC.CreateResource(ctx, &cloudcontrol.CreateResourceInput{
		TypeName:     &typeName,
		DesiredState: &desiredState,
	})
	if err != nil {
		return "", "", err
	}
	if out.ProgressEvent == nil {
		return "", "", fmt.Errorf("create %s: no progress event returned", typeName)
	}
	return aws.ToString(out.ProgressEvent.RequestToken), aws.ToString(out.ProgressEvent.Identifier), nil
}

func (m CCResourceMutator) DeleteResource(ctx context.Context, typeName, identifier string) (string, error) {
	out, err := m.CC.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
		TypeName:   &typeName,
		Identifier: &identifier,
	})
	if err != nil {
		return "", err
	}
	if out.ProgressEvent == nil {
		return "", fmt.Errorf("delete %s: no progress event returned", typeName)
	}
	return aws.ToString(out.ProgressEvent.RequestToken), nil
}

func (m CCResourceMutator) UpdateResource(ctx context.Context, typeName, identifier, patchDocument string) (string, error) {
	tokenFn := m.NewIdempotencyToken
	if tokenFn == nil {
		tokenFn = func() string { return "a1s-update-token" }
	}
	out, err := m.CC.UpdateResource(ctx, &cloudcontrol.UpdateResourceInput{
		TypeName:      &typeName,
		Identifier:    &identifier,
		PatchDocument: &patchDocument,
		ClientToken:   aws.String(tokenFn()),
	})
	if err != nil {
		return "", err
	}
	if out.ProgressEvent == nil {
		return "", fmt.Errorf("update %s: no progress event returned", typeName)
	}
	return aws.ToString(out.ProgressEvent.RequestToken), nil
}

type CCMutationWaiter struct{ CC *cloudcontrol.Client }

func (w CCMutationWaiter) Wait(ctx context.Context, token string, maxWait time.Duration) error {
	waiter := cloudcontrol.NewResourceRequestSuccessWaiter(w.CC)
	return waiter.Wait(ctx, &cloudcontrol.GetResourceRequestStatusInput{RequestToken: &token}, maxWait)
}

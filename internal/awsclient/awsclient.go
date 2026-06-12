// Package awsclient holds the AWS SDK-backed implementations of the app's
// loader, mutator, and waiter seams: SSO account/role listing, region and
// CloudFormation type discovery, CloudControl resource paging, schema
// description, and resource mutation with completion waiters. All
// aws-sdk-go-v2 usage is isolated here; the UI consumes these only through
// the interfaces defined alongside them. The package imports typecache only
// for the shared TypeDescription alias.
package awsclient

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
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
	return l.ListAccountsAndRolesStream(ctx, token, nil)
}

// AccountRoleUpdate is one incremental SSO account-role discovery update.
// AccountsDiscovered and AccountsCompleted are deltas so callers can aggregate
// progress across registrations while Items carries newly completed role rows.
type AccountRoleUpdate struct {
	Items              []AccountRole
	AccountsDiscovered int
	AccountsCompleted  int
}

// ListAccountsAndRolesStream fans out role pagination per account while account
// pagination is still running. emit is called from a single goroutine with
// progress deltas and account-role batches so UI callers can stream rows before
// the full refresh is complete. The returned slice contains the complete, sorted
// result set.
func (l SSOAccountLister) ListAccountsAndRolesStream(ctx context.Context, token string, emit func(AccountRoleUpdate) bool) ([]AccountRole, error) {
	return l.listRolesForAccounts(ctx, token, emit)
}

type ssoAccountInfo struct {
	id   string
	name string
}

const ssoAccountRoleConcurrency = 8

type ssoAccountRoleBatch struct {
	update AccountRoleUpdate
	err    error
}

func (l SSOAccountLister) listRolesForAccounts(ctx context.Context, token string, emit func(AccountRoleUpdate) bool) ([]AccountRole, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan ssoAccountInfo, ssoAccountRoleConcurrency)
	results := make(chan ssoAccountRoleBatch, ssoAccountRoleConcurrency*2)
	var wg sync.WaitGroup
	for range ssoAccountRoleConcurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.roleWorker(ctx, cancel, token, jobs, results)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(jobs)
		l.pageAccountsIntoJobs(ctx, cancel, token, jobs, results)
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	items, err := collectAccountRoleBatches(ctx, cancel, results, emit)
	if err != nil {
		return nil, err
	}
	sortAccountRoles(items)
	return items, nil
}

// roleWorker drains account jobs, listing each account's roles and reporting
// one completed-account batch per job. The first role-listing error cancels
// the whole fan-out.
func (l SSOAccountLister) roleWorker(ctx context.Context, cancel context.CancelFunc, token string, jobs <-chan ssoAccountInfo, results chan<- ssoAccountRoleBatch) {
	for acct := range jobs {
		items, err := l.listRolesForAccount(ctx, token, acct)
		select {
		case results <- ssoAccountRoleBatch{update: AccountRoleUpdate{Items: items, AccountsCompleted: 1}, err: err}:
		case <-ctx.Done():
			return
		}
		if err != nil {
			cancel()
			return
		}
	}
}

// pageAccountsIntoJobs pages the SSO account list, reporting each discovered
// account as a progress batch and queueing it for role listing. A paging
// error is reported as a batch and cancels the whole fan-out.
func (l SSOAccountLister) pageAccountsIntoJobs(ctx context.Context, cancel context.CancelFunc, token string, jobs chan<- ssoAccountInfo, results chan<- ssoAccountRoleBatch) {
	accountPager := sso.NewListAccountsPaginator(l.SSO, &sso.ListAccountsInput{
		AccessToken: &token,
		MaxResults:  aws.Int32(100),
	})
	for accountPager.HasMorePages() {
		page, err := accountPager.NextPage(ctx)
		if err != nil {
			sendSsoAccountRoleBatch(ctx, results, ssoAccountRoleBatch{err: fmt.Errorf("list accounts: %w", err)})
			cancel()
			return
		}
		for _, acct := range page.AccountList {
			accountID := aws.ToString(acct.AccountId)
			if accountID == "" {
				continue
			}
			if !sendSsoAccountRoleBatch(ctx, results, ssoAccountRoleBatch{update: AccountRoleUpdate{AccountsDiscovered: 1}}) {
				return
			}
			select {
			case jobs <- ssoAccountInfo{id: accountID, name: aws.ToString(acct.AccountName)}:
			case <-ctx.Done():
				return
			}
		}
	}
}

// collectAccountRoleBatches drains the results stream until the workers
// close it: it aggregates completed rows, forwards non-empty updates to emit,
// and converts the first batch error — or an emit-requested stop — into the
// returned error. Batches after the first error are drained and discarded so
// the in-flight workers can finish.
func collectAccountRoleBatches(ctx context.Context, cancel context.CancelFunc, results <-chan ssoAccountRoleBatch, emit func(AccountRoleUpdate) bool) ([]AccountRole, error) {
	items := make([]AccountRole, 0, 64)
	var firstErr error
	for batch := range results {
		if batch.err != nil && firstErr == nil {
			firstErr = batch.err
			cancel()
			continue
		}
		if firstErr != nil {
			continue
		}
		items = append(items, batch.update.Items...)
		if emit != nil && !emptyAccountRoleUpdate(batch.update) && !emit(batch.update) {
			cancel()
			if err := ctx.Err(); err != nil {
				firstErr = err
			} else {
				firstErr = context.Canceled
			}
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return items, nil
}

func sendSsoAccountRoleBatch(ctx context.Context, results chan<- ssoAccountRoleBatch, batch ssoAccountRoleBatch) bool {
	select {
	case results <- batch:
		return true
	case <-ctx.Done():
		return false
	}
}

func emptyAccountRoleUpdate(update AccountRoleUpdate) bool {
	return len(update.Items) == 0 && update.AccountsDiscovered == 0 && update.AccountsCompleted == 0
}

func (l SSOAccountLister) listRolesForAccount(ctx context.Context, token string, acct ssoAccountInfo) ([]AccountRole, error) {
	rolePager := sso.NewListAccountRolesPaginator(l.SSO, &sso.ListAccountRolesInput{
		AccountId:   &acct.id,
		AccessToken: &token,
		MaxResults:  aws.Int32(100),
	})
	items := make([]AccountRole, 0, 4)
	for rolePager.HasMorePages() {
		roles, err := rolePager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list account roles: %w", err)
		}
		for _, role := range roles.RoleList {
			roleName := aws.ToString(role.RoleName)
			if roleName == "" {
				continue
			}
			items = append(items, AccountRole{
				AccountID:   acct.id,
				AccountName: acct.name,
				RoleName:    roleName,
			})
		}
	}
	sortAccountRoles(items)
	return items, nil
}

func sortAccountRoles(items []AccountRole) {
	slices.SortFunc(items, func(a, b AccountRole) int {
		if cmp := strings.Compare(firstNonEmpty(a.AccountName, a.AccountID), firstNonEmpty(b.AccountName, b.AccountID)); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.AccountID, b.AccountID); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.RoleName, b.RoleName)
	})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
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
		Description:      aws.ToString(out.Description),
		DeprecatedStatus: string(out.DeprecatedStatus),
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

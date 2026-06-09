package main

import (
	"charm.land/bubbles/v2/list"

	"github.com/aws/aws-sdk-go-v2/service/account"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

type accountLister = awsclient.AccountLister
type regionLister = awsclient.RegionLister
type typeLister = awsclient.TypeLister
type resourceLister = awsclient.ResourceLister
type schemaDescriber = awsclient.SchemaDescriber
type resourceMutator = awsclient.ResourceMutator
type mutationWaiter = awsclient.MutationWaiter

func resourceTypeItems(types []awsclient.ResourceType) []list.Item {
	items := make([]list.Item, 0, len(types))
	for _, t := range types {
		items = append(items, resourceTypeItem{typeName: t.TypeName})
	}
	return items
}

func accountRoleItems(roles []awsclient.AccountRole) []accountRoleItem {
	items := make([]accountRoleItem, 0, len(roles))
	for _, r := range roles {
		items = append(items, accountRoleItem{
			accountID:   r.AccountID,
			accountName: r.AccountName,
			roleName:    r.RoleName,
		})
	}
	return items
}

func accountRolesFromItems(items []accountRoleItem) []scopecache.AccountRole {
	roles := make([]scopecache.AccountRole, 0, len(items))
	for _, item := range items {
		roles = append(roles, scopecache.AccountRole{
			AccountID:   item.accountID,
			AccountName: item.accountName,
			RoleName:    item.roleName,
		})
	}
	return roles
}

func accountRoleItemsFromCache(roles []scopecache.AccountRole) []accountRoleItem {
	items := make([]accountRoleItem, 0, len(roles))
	for _, role := range roles {
		items = append(items, accountRoleItem{
			accountID:   role.AccountID,
			accountName: role.AccountName,
			roleName:    role.RoleName,
		})
	}
	return items
}

func regionItems(regions []awsclient.Region) []regionItem {
	items := make([]regionItem, 0, len(regions))
	for _, r := range regions {
		items = append(items, regionItem{name: r.Name, optStatus: r.OptStatus})
	}
	return items
}

func regionsFromItems(items []regionItem) []scopecache.Region {
	regions := make([]scopecache.Region, 0, len(items))
	for _, item := range items {
		regions = append(regions, scopecache.Region{Name: item.name, OptStatus: item.optStatus})
	}
	return regions
}

func regionItemsFromCache(regions []scopecache.Region) []regionItem {
	items := make([]regionItem, 0, len(regions))
	for _, region := range regions {
		items = append(items, regionItem{name: region.Name, optStatus: region.OptStatus})
	}
	return items
}

func (s *awsSession) typeLister() typeLister {
	return awsclient.CFNTypeLister{CFN: s.cfnClient()}
}

func (s *awsSession) resourceLister() resourceLister {
	return awsclient.CCResourceLister{CC: s.ccClient()}
}

func (s *awsSession) schemaDescriber() schemaDescriber {
	return awsclient.CFNSchemaDescriber{CFN: s.cfnClient()}
}

func (s *awsSession) mutator() resourceMutator {
	return awsclient.CCResourceMutator{CC: s.ccClient(), NewIdempotencyToken: newIdempotencyToken}
}

func (s *awsSession) mutationWaiter() mutationWaiter {
	return awsclient.CCMutationWaiter{CC: s.ccClient()}
}

// providers optionally overrides how the model constructs its AWS loaders. Each
// nil func falls back to the production awsSession accessor above, so the zero
// value reproduces production wiring exactly.
type providers struct {
	accounts  func(*ssoClient) accountLister
	regions   func(credentialResolution) regionLister
	types     func(*awsSession) typeLister
	resources func(*awsSession) resourceLister
	schema    func(*awsSession) schemaDescriber
	mutator   func(*awsSession) resourceMutator
	waiter    func(*awsSession) mutationWaiter
	detail    func(*awsSession) fetch.DetailGetter
}

func (m *model) accountLister(c *ssoClient) accountLister {
	if m.providers.accounts != nil {
		return m.providers.accounts(c)
	}
	return awsclient.SSOAccountLister{SSO: c.sso}
}

func (m *model) regionListerForCredential(resolved credentialResolution) regionLister {
	if m.providers.regions != nil {
		return m.providers.regions(resolved)
	}
	cfg := resolved.Config
	cfg.Credentials = resolved.Provider
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return awsclient.AccountRegionLister{Account: account.NewFromConfig(cfg)}
}

func (m *model) typeLister() typeLister {
	if m.providers.types != nil {
		return m.providers.types(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.typeLister()
	}
	if member := m.primaryGroupMember(); member != nil {
		return member.typeLister()
	}
	return m.aws.typeLister()
}

func (m *model) resourceLister() resourceLister {
	if m.providers.resources != nil {
		return m.providers.resources(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.resourceLister()
	}
	return m.aws.resourceLister()
}

func (m *model) schemaDescriber() schemaDescriber {
	if m.providers.schema != nil {
		return m.providers.schema(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.schemaDescriber()
	}
	if member := m.primaryGroupMember(); member != nil {
		return member.schemaDescriber()
	}
	return m.aws.schemaDescriber()
}

func (m *model) mutator() resourceMutator {
	if m.providers.mutator != nil {
		return m.providers.mutator(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.mutator()
	}
	return m.aws.mutator()
}

func (m *model) mutationWaiter() mutationWaiter {
	if m.providers.waiter != nil {
		return m.providers.waiter(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.mutationWaiter()
	}
	return m.aws.mutationWaiter()
}

func (m *model) detailGetter() fetch.DetailGetter {
	if m.providers.detail != nil {
		return m.providers.detail(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.detailGetter()
	}
	return m.aws.detailGetter()
}

// priorityDetailGetter resolves the foreground (priority) detail lane's getter.
func (m *model) priorityDetailGetter() fetch.DetailGetter {
	if m.providers.detail != nil {
		return m.providers.detail(m.aws)
	}
	if m.activeRegionScope != nil {
		return m.activeRegionScope.priorityDetailGetter()
	}
	return m.aws.priorityDetailGetter()
}

func (m *model) primaryGroupMember() *resourceContextRuntime {
	if len(m.activeGroupMembers) == 0 {
		return nil
	}
	return m.activeGroupMembers[0]
}

package main

import (
	"charm.land/bubbles/v2/list"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"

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
	return awsclient.CCResourceMutator{CC: s.ccClient(), NewIdempotencyToken: mutate.NewIdempotencyToken}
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

// resolveActive encodes the active-browse client-resolution ladder once:
// provider override → active RegionScope runtime → (groupRead only) the
// group's primary member → the session's own clients. groupRead marks client
// kinds a group browse may serve from its first member: type listing and
// schema description are region-agnostic reads, while resource listing,
// mutation, and the detail lanes must bind to a specific member scope (their
// callers route per-member through the ForScope resolvers instead).
func resolveActive[T any](m *model, override func(*awsSession) T, fromRuntime func(*resourceContextRuntime) T, fromSession func(*awsSession) T, groupRead bool) T {
	if override != nil {
		return override(m.aws)
	}
	if m.activeRegionScope != nil {
		return fromRuntime(m.activeRegionScope)
	}
	if groupRead {
		if member := m.primaryGroupMember(); member != nil {
			return fromRuntime(member)
		}
	}
	return fromSession(m.aws)
}

func (m *model) typeLister() typeLister {
	return resolveActive(m, m.providers.types, (*resourceContextRuntime).typeLister, (*awsSession).typeLister, true)
}

func (m *model) resourceLister() resourceLister {
	return resolveActive(m, m.providers.resources, (*resourceContextRuntime).resourceLister, (*awsSession).resourceLister, false)
}

func (m *model) schemaDescriber() schemaDescriber {
	return resolveActive(m, m.providers.schema, (*resourceContextRuntime).schemaDescriber, (*awsSession).schemaDescriber, true)
}

func (m *model) mutator() resourceMutator {
	return resolveActive(m, m.providers.mutator, (*resourceContextRuntime).mutator, (*awsSession).mutator, false)
}

func (m *model) mutationWaiter() mutationWaiter {
	return resolveActive(m, m.providers.waiter, (*resourceContextRuntime).mutationWaiter, (*awsSession).mutationWaiter, false)
}

func (m *model) detailGetter() fetch.DetailGetter {
	return resolveActive(m, m.providers.detail, (*resourceContextRuntime).detailGetter, (*awsSession).detailGetter, false)
}

// priorityDetailGetter resolves the foreground (priority) detail lane's getter.
func (m *model) priorityDetailGetter() fetch.DetailGetter {
	return resolveActive(m, m.providers.detail, (*resourceContextRuntime).priorityDetailGetter, (*awsSession).priorityDetailGetter, false)
}

func (m *model) primaryGroupMember() *resourceContextRuntime {
	if len(m.activeGroupMembers) == 0 {
		return nil
	}
	return m.activeGroupMembers[0]
}

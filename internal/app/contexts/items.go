package contexts

import (
	"fmt"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

// List item adapters shared by the credential/scope pickers.

// AccountRoleItem is a selectable account+role pair.
type AccountRoleItem struct {
	AccountID   string
	AccountName string
	RoleName    string
}

func (i AccountRoleItem) Title() string {
	account := firstNonEmpty(i.AccountName, i.AccountID)
	if account == "" {
		return i.RoleName
	}
	return fmt.Sprintf("%s @ %s", i.RoleName, account)
}
func (i AccountRoleItem) Description() string { return i.AccountID }
func (i AccountRoleItem) FilterValue() string {
	return i.RoleName + " " + i.AccountName + " " + i.AccountID
}

type RegionItem struct {
	Name      string
	OptStatus string
}

func (i RegionItem) Title() string       { return i.Name }
func (i RegionItem) Description() string { return i.OptStatus }
func (i RegionItem) FilterValue() string { return i.Name + " " + i.OptStatus }

func AccountRoleItems(roles []awsclient.AccountRole) []AccountRoleItem {
	items := make([]AccountRoleItem, 0, len(roles))
	for _, r := range roles {
		items = append(items, AccountRoleItem{
			AccountID:   r.AccountID,
			AccountName: r.AccountName,
			RoleName:    r.RoleName,
		})
	}
	return items
}

func AccountRolesFromItems(items []AccountRoleItem) []scopecache.AccountRole {
	roles := make([]scopecache.AccountRole, 0, len(items))
	for _, item := range items {
		roles = append(roles, scopecache.AccountRole{
			AccountID:   item.AccountID,
			AccountName: item.AccountName,
			RoleName:    item.RoleName,
		})
	}
	return roles
}

func AccountRoleItemsFromCache(roles []scopecache.AccountRole) []AccountRoleItem {
	items := make([]AccountRoleItem, 0, len(roles))
	for _, role := range roles {
		items = append(items, AccountRoleItem{
			AccountID:   role.AccountID,
			AccountName: role.AccountName,
			RoleName:    role.RoleName,
		})
	}
	return items
}

func RegionItems(regions []awsclient.Region) []RegionItem {
	items := make([]RegionItem, 0, len(regions))
	for _, r := range regions {
		items = append(items, RegionItem{Name: r.Name, OptStatus: r.OptStatus})
	}
	return items
}

func RegionsFromItems(items []RegionItem) []scopecache.Region {
	regions := make([]scopecache.Region, 0, len(items))
	for _, item := range items {
		regions = append(regions, scopecache.Region{Name: item.Name, OptStatus: item.OptStatus})
	}
	return regions
}

func RegionItemsFromCache(regions []scopecache.Region) []RegionItem {
	items := make([]RegionItem, 0, len(regions))
	for _, region := range regions {
		items = append(items, RegionItem{Name: region.Name, OptStatus: region.OptStatus})
	}
	return items
}

// SDKProfileItem is one discovered shared-config profile in the SDK profile
// picker. Kind/Region are best-effort enrichment and may be blank.
type SDKProfileItem struct {
	Name   string
	Kind   string
	Region string
}

func SDKProfileItems(profiles []awsclient.SDKProfile) []SDKProfileItem {
	items := make([]SDKProfileItem, 0, len(profiles))
	for _, p := range profiles {
		items = append(items, SDKProfileItem{Name: p.Name, Kind: p.Kind, Region: p.Region})
	}
	return items
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

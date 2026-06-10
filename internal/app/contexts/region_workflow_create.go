package contexts

// This file owns region-scope creation: planning the credential/region pairs
// from the picker selection, alias-conflict checks, and the config mutation
// that materializes the scopes (plus a wrapping group when several are
// created together). The picker flow lives in region_workflow.go.

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (f *RegionScopeFlow) submitSelectedRegions(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	regions := f.selectedRegions()
	if len(regions) == 0 {
		h.SetStatus("⚠ mark or select region rows to create")
		return nil
	}
	return f.createRegionScopes(c, h, regions)
}

type regionScopeCreatePlan struct {
	credentialID config.CredentialID
	region       string
	alias        string
}

func (f *RegionScopeFlow) createRegionScopes(c *Component, h Host, regions []string) tea.Cmd {
	s := &c.Table
	_ = s
	plans := f.createPlans(c, h, regions)
	if len(plans) == 0 {
		h.SetStatus("⚠ no selected credential/region pairs are valid")
		return nil
	}
	aliases := make([]string, 0, len(plans)+1)
	for _, plan := range plans {
		aliases = append(aliases, plan.alias)
	}
	if conflict := FirstTargetAliasConflict(c.Index, aliases); conflict != "" {
		h.SetStatus("⚠ scope alias already exists: " + conflict)
		return nil
	}
	groupAlias := ""
	if len(plans) > 1 {
		groupBase := f.CredentialAlias
		if len(f.SelectedCreds) > 1 {
			groupBase = "selected"
		}
		groupAlias = DefaultGroupAlias(groupBase, regions, c.Index)
		if _, exists := c.Index.ScopeByAlias(groupAlias); exists || ContainsString(aliases, groupAlias) {
			h.SetStatus("⚠ scope alias already exists: " + groupAlias)
			return nil
		}
	}

	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		members := make([]config.RegionScopeID, 0, len(plans))
		for _, plan := range plans {
			id := NewRegionScopeID(plan.alias, *cfg)
			cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
				ID:           id,
				Alias:        plan.alias,
				CredentialID: plan.credentialID,
				Region:       plan.region,
			})
			cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
				Alias:     plan.alias,
				OwnerKind: config.AliasOwnerRegionScope,
				OwnerID:   string(id),
			})
			members = append(members, id)
		}
		if groupAlias != "" {
			groupID := NewGroupScopeID(groupAlias, *cfg)
			cfg.GroupScopes = append(cfg.GroupScopes, config.GroupScope{
				ID:             groupID,
				Alias:          groupAlias,
				RegionScopeIDs: members,
			})
			cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
				Alias:     groupAlias,
				OwnerKind: config.AliasOwnerGroupScope,
				OwnerID:   string(groupID),
			})
		}
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not create region scopes: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	_ = c.open(h, TableResources)
	status := fmt.Sprintf("created %d region scope(s)", len(plans))
	if groupAlias != "" {
		status += " and group " + groupAlias
	}
	h.SetStatus(status)
	return nil
}

func (f *RegionScopeFlow) createPlans(c *Component, h Host, regions []string) []regionScopeCreatePlan {
	plans := make([]regionScopeCreatePlan, 0)
	for _, region := range regions {
		for _, credentialID := range f.RegionSources[region] {
			if !containsCredentialID(f.SelectedCreds, credentialID) {
				continue
			}
			credentialAlias := credentialAlias(c, h, credentialID)
			aliases := DefaultRegionScopeAliases(credentialAlias, []string{region})
			if len(aliases) == 0 {
				continue
			}
			plans = append(plans, regionScopeCreatePlan{
				credentialID: credentialID,
				region:       region,
				alias:        aliases[0],
			})
		}
	}
	return plans
}

func resourceCredentialSelectionLabel(c *Component, h Host, ids []config.CredentialID) string {
	if len(ids) == 0 {
		return ""
	}
	if len(ids) == 1 {
		return credentialAlias(c, h, ids[0])
	}
	return fmt.Sprintf("%d credentials", len(ids))
}

func containsCredentialID(ids []config.CredentialID, id config.CredentialID) bool {
	for _, existing := range ids {
		if existing == id {
			return true
		}
	}
	return false
}

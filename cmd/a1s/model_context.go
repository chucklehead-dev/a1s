package main

import (
	"context"
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (m *model) resumeActiveScope() (tea.Cmd, bool) {
	if m.contexts.Runtime == nil || !m.cfg.ActiveScopeComplete() {
		return nil, false
	}
	ref, typeName, ok := m.contexts.Index.ResolveActiveScope(m.cfg.ActiveScope)
	if !ok {
		return nil, false
	}
	return m.activateTarget(ref, typeName, false)
}

func (m *model) activateTarget(ref config.ScopeRef, typeName string, persist bool) (tea.Cmd, bool) {
	if m.contexts.Runtime == nil || !ref.Complete() || strings.TrimSpace(typeName) == "" {
		return nil, false
	}
	if !m.prepareTargetRuntime(ref, typeName, persist, contexts.RetryActivateTarget) {
		return nil, false
	}
	if persist {
		m.persistActiveScope(ref, typeName)
	}
	return tea.Batch(m.startResourceList(), m.startScopeWatch()), true
}

func (m *model) activateTargetForTypeSelection(ref config.ScopeRef) (tea.Cmd, bool) {
	if m.contexts.Runtime == nil || !ref.Complete() {
		return nil, false
	}
	if !m.prepareTargetRuntime(ref, "", false, contexts.RetryActivateTargetForTypeSelection) {
		return nil, false
	}
	m.setScreen(screenResourceType)
	m.setOverlay(overlayNone)
	m.status = ""
	return tea.Batch(m.resourceType.enter(m), m.startScopeWatch()), true
}

func (m *model) prepareTargetRuntime(ref config.ScopeRef, typeName string, persist bool, retryKind contexts.ChallengeRetryKind) bool {
	resourceContextID, ok := ref.RegionScopeID()
	if ok {
		resolved, err := m.contexts.Runtime.ResourceContext(context.Background(), resourceContextID)
		if err != nil {
			if m.contexts.OpenCredentialChallenge(m, err, contexts.ChallengeRetry{
				Kind:     retryKind,
				Target:   ref,
				TypeName: typeName,
				Persist:  persist,
			}) {
				return false
			}
			m.status = "⚠ " + awserror.Format(err)
			return false
		}
		m.activeTarget = ref
		m.activeRegionScope = resolved
		m.activeGroupScopeID = ""
		m.activeGroupMembers = nil
		m.browseRegionScopeID = resourceContextID
		m.aws = awsSessionForRegionScope(resolved, typeName)
		m.setScopeAccent(m.scopeAccentForTarget(ref))
		return true
	}
	groupContextID, ok := ref.GroupScopeID()
	if ok {
		members, err := m.contexts.Runtime.ResourceContextsForTarget(context.Background(), ref)
		if err != nil {
			if m.contexts.OpenCredentialChallenge(m, err, contexts.ChallengeRetry{
				Kind:     retryKind,
				Target:   ref,
				TypeName: typeName,
				Persist:  persist,
			}) {
				return false
			}
			m.status = "⚠ " + awserror.Format(err)
			return false
		}
		m.activeTarget = ref
		m.activeRegionScope = nil
		m.activeGroupScopeID = groupContextID
		m.activeGroupMembers = members
		m.browseRegionScopeID = ""
		m.aws = awsSessionForGroupScope(m.contexts.Index.GroupScopes[groupContextID], members, typeName)
		m.setScopeAccent(m.scopeAccentForTarget(ref))
		return true
	}
	return false
}

// scopeAccentForTarget resolves the per-scope accent override for an
// activated target: a region scope's own accent wins over its credential's;
// a group scope carries only its own. Invalid colors are ignored, falling
// back to the next layer and finally to the theme accent ("").
func (m *model) scopeAccentForTarget(ref config.ScopeRef) string {
	if id, ok := ref.RegionScopeID(); ok {
		rs, ok := m.contexts.Index.RegionScopes[id]
		if !ok {
			return ""
		}
		if c := theme.ValidColor(rs.Accent); c != "" {
			return c
		}
		return theme.ValidColor(m.contexts.Index.Credentials[rs.CredentialID].Accent)
	}
	if id, ok := ref.GroupScopeID(); ok {
		return theme.ValidColor(m.contexts.Index.GroupScopes[id].Accent)
	}
	return ""
}

// activeAccentTarget resolves the browse target the :accent command mutates —
// the active region scope or group scope — plus its display alias for status
// wording. Tag scopes join here once they become activatable.
func (m *model) activeAccentTarget() (config.ScopeRef, string, bool) {
	if m.activeRegionScope != nil {
		id := m.activeRegionScope.ID()
		alias := string(id)
		if rs, ok := m.contexts.Index.RegionScopes[id]; ok && strings.TrimSpace(rs.Alias) != "" {
			alias = rs.Alias
		}
		return config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(id)}, alias, true
	}
	if m.activeGroupScopeID != "" {
		return config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(m.activeGroupScopeID)}, m.groupAlias(), true
	}
	return config.ScopeRef{}, "", false
}

// targetOwnAccent reads the target's own persisted accent — never the
// credential fallback — for the :accent usage line.
func (m *model) targetOwnAccent(ref config.ScopeRef) string {
	if id, ok := ref.RegionScopeID(); ok {
		return m.contexts.Index.RegionScopes[id].Accent
	}
	if id, ok := ref.GroupScopeID(); ok {
		return m.contexts.Index.GroupScopes[id].Accent
	}
	return ""
}

// setScopeAccentInConfig writes accent ("" clears) onto the target's own
// config entry; the caller persists and re-resolves the live override.
func setScopeAccentInConfig(cfg *config.Config, ref config.ScopeRef, accent string) {
	if id, ok := ref.RegionScopeID(); ok {
		for i := range cfg.RegionScopes {
			if cfg.RegionScopes[i].ID == id {
				cfg.RegionScopes[i].Accent = accent
			}
		}
		return
	}
	if id, ok := ref.GroupScopeID(); ok {
		for i := range cfg.GroupScopes {
			if cfg.GroupScopes[i].ID == id {
				cfg.GroupScopes[i].Accent = accent
			}
		}
	}
}

// setScopeAccent records the active target's accent override ("" = none) and
// refreshes the live Styles value when it changed.
func (m *model) setScopeAccent(accent string) {
	if m.scopeAccent == accent {
		return
	}
	m.scopeAccent = accent
	m.refreshStyles()
}

func (m *model) persistActiveScope(ref config.ScopeRef, typeName string) {
	m.activeTarget = ref
	m.cfg.ActiveScope = config.ActiveScope{Kind: ref.Kind, ID: ref.ID, ResourceType: typeName}
	m.persistConfig()
}

func awsSessionForRegionScope(rt *contexts.RegionRuntime, typeName string) *awsSession {
	identity := rt.CredentialIdentity()
	accountName := identity.AccountName
	if accountName == "" {
		accountName = string(rt.ID())
	}
	roleName := identity.RoleName
	if roleName == "" {
		roleName = string(identity.CredentialID)
	}
	return &awsSession{
		accountID:   identity.AccountID,
		accountName: accountName,
		roleName:    roleName,
		region:      rt.Region(),
		typeName:    typeName,
	}
}

func awsSessionForGroupScope(group config.GroupScope, members []*contexts.RegionRuntime, typeName string) *awsSession {
	region := "group"
	if len(members) == 1 {
		region = members[0].Region()
	}
	alias := group.Alias
	if alias == "" {
		alias = string(group.ID)
	}
	return &awsSession{
		accountName: alias,
		roleName:    "GroupScope",
		region:      region,
		typeName:    typeName,
	}
}

// groupBrowse tracks the in-flight state of browsing a GroupScope: how many
// member page loads are pending (drives the spinner and the list loading flag)
// and the per-member listing errors collected for the grouped-errors overlay.
// Reset when a browse starts (startResourceList) and when scope state is torn
// down (context deletion).
type groupBrowse struct {
	listingErrors []listingError
	pageLoads     int
}

func (m *model) loadGroupResourcePages(nextTokens map[config.RegionScopeID]*string) tea.Cmd {
	if m.activeGroupScopeID == "" || len(m.activeGroupMembers) == 0 {
		return nil
	}
	targetScope := groupContextBrowseScope(m.activeGroupScopeID)
	cmds := make([]tea.Cmd, 0, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		rowScope := resourceContextBrowseScope(member.ID())
		var nextToken *string
		if nextTokens != nil {
			var ok bool
			nextToken, ok = nextTokens[member.ID()]
			if !ok {
				continue
			}
		}
		cmds = append(cmds, m.loadGroupResourcePageCmd(member, targetScope, rowScope, nextToken))
	}
	m.groupBrowse.pageLoads = len(cmds)
	return tea.Batch(cmds...)
}

func (m *model) loadNextGroupResourcePage(rowScope browseScope, nextToken *string) tea.Cmd {
	if m.activeGroupScopeID == "" || nextToken == nil {
		return nil
	}
	member := m.groupMemberByScope(rowScope)
	if member == nil {
		return nil
	}
	m.groupBrowse.pageLoads++
	m.spinnerActive = true
	return m.loadGroupResourcePageCmd(member, groupContextBrowseScope(m.activeGroupScopeID), resourceContextBrowseScope(member.ID()), nextToken)
}

func (m *model) loadGroupResourcePageCmd(member *contexts.RegionRuntime, targetScope, rowScope browseScope, nextToken *string) tea.Cmd {
	return browse.LoadPageForTarget(
		member.ResourceLister(),
		m.gen,
		m.aws.typeName,
		targetScope,
		rowScope,
		nextToken,
		m.browse.Session.FetchCfg.PageSize,
	)
}

func (m *model) groupMemberByScope(scope browseScope) *contexts.RegionRuntime {
	if scope.RegionID == "" {
		return nil
	}
	for _, member := range m.activeGroupMembers {
		if member.ID() == scope.RegionID {
			return member
		}
	}
	return nil
}

// groupOrigin aliases the browse cluster's row-provenance label type.
type groupOrigin = browse.Origin

func (m *model) groupOriginForScope(scope browseScope) groupOrigin {
	out := groupOrigin{Context: string(scope.RegionID)}
	if out.Context == "" {
		out.Context = scope.CacheKey()
	}
	member := m.groupMemberByScope(scope)
	if member == nil {
		return out
	}
	if alias := member.Alias(); alias != "" {
		out.Context = alias
	} else if id := member.ID(); id != "" {
		out.Context = string(id)
	}
	identity := member.CredentialIdentity()
	out.Identity = credentialIdentityLabel(identity)
	out.AccountID = identity.AccountID
	out.Region = member.Region()
	return out
}

func credentialIdentityLabel(identity contexts.CredentialIdentity) string {
	account := identity.AccountName
	if identity.AccountID != "" {
		if account != "" && account != identity.AccountID {
			account += " (" + identity.AccountID + ")"
		} else {
			account = identity.AccountID
		}
	}
	switch {
	case account != "" && identity.RoleName != "":
		return identity.RoleName + " @ " + account
	case account != "":
		return account
	case identity.RoleName != "":
		return identity.RoleName
	case identity.CredentialID != "":
		return string(identity.CredentialID)
	case identity.Provider != "":
		return string(identity.Provider)
	default:
		return ""
	}
}

func (m *model) groupAlias() string {
	if m.activeGroupScopeID == "" {
		return ""
	}
	if group, ok := m.contexts.Index.GroupScopes[m.activeGroupScopeID]; ok {
		if strings.TrimSpace(group.Alias) != "" {
			return group.Alias
		}
	}
	return string(m.activeGroupScopeID)
}

func (m *model) recordGroupListingError(msg browse.PageErrMsg) {
	member := m.groupMemberByScope(msg.RowScope)
	err := listingError{
		GroupScopeID:  m.activeGroupScopeID,
		RegionScopeID: msg.RowScope.RegionID,
		ResourceType:  msg.Stamp.TypeName,
		OccurredAt:    time.Now(),
		Err:           msg.Err,
	}
	if member != nil {
		err.Alias = member.Alias()
		err.Region = member.Region()
	}
	m.groupBrowse.listingErrors = append(m.groupBrowse.listingErrors, err)
}

func (m *model) noteGroupPageDone() {
	if m.groupBrowse.pageLoads > 0 {
		m.groupBrowse.pageLoads--
	}
	m.spinnerActive = m.groupBrowse.pageLoads > 0
}

func (m *model) groupListingErrorCount() int {
	if m.activeGroupScopeID == "" {
		return 0
	}
	return len(m.groupBrowse.listingErrors)
}

func (m *model) loadGroupResourceDetail(ref resourceRef) tea.Cmd {
	member := m.groupMemberByScope(ref.Scope)
	if member == nil {
		return nil
	}
	return browse.LoadDetail(member.PriorityDetailGetter(), m.gen, m.aws.typeName, ref)
}

func targetRefForRegionScope(id config.RegionScopeID) config.ScopeRef {
	return config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(id)}
}

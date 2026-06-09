package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

func (m model) shellBodyTitle() string {
	if m.overlay == overlaySaveExport {
		return m.resourceListTitle()
	}
	if m.overlay != overlayNone && m.overlay != overlayTypePalette {
		return overlayLabel(m.overlay)
	}
	switch m.state {
	case screenResourceType:
		return ""
	case screenResourceList:
		return m.resourceListTitle()
	case screenResourceDetail:
		return m.resourceDetailTitle()
	case screenDeviceAuth:
		return "auth"
	case screenContextTable:
		return m.contextTable.displayTitle()
	default:
		return ""
	}
}

func (m model) resourceListTitle() string {
	count := len(m.resourceList.ids)
	filter := strings.TrimSpace(m.resourceList.filterQuery)
	if filter != "" {
		count = m.resourceList.matchCount()
	}
	if m.aws == nil {
		return tableTitleWithFilter("resources", "", count, filter)
	}
	scope := m.activeScopeDisplayAlias()
	if scope == "" {
		scope = "resources"
	}
	typeName := strings.TrimSpace(m.aws.typeName)
	if typeName == "" {
		return tableTitleWithFilter(scope, "", count, filter)
	}
	return tableTitleWithFilter(shortResourceTypeName(typeName), scope, count, filter)
}

func (m model) resourceDetailTitle() string {
	details := m.resourceDetailTitleDetails()
	if details == "" {
		return "YAML"
	}
	title := "YAML" + titlePunctStyle.Render("(") + titleScopeStyle.Render(details) + titlePunctStyle.Render(")")
	if m.width > 0 {
		maxWidth := m.width - 5
		if maxWidth < 1 {
			maxWidth = 1
		}
		title = ansiTruncate(title, maxWidth)
	}
	return title
}

func (m model) resourceDetailTitleDetails() string {
	ref := m.resourceDtl.ref(&m)
	if ref.identifier == "" {
		return ""
	}
	origin := m.originForScope(ref.scope)
	scope := firstNonEmpty(origin.Context, m.activeScopeDisplayAlias(), ref.scope.cacheKey(), "n/a")
	return strings.Join([]string{scope, ref.identifier}, "/")
}

func (m model) awsAccountID() string {
	if m.aws == nil {
		return ""
	}
	return m.aws.accountID
}

func (m model) awsRegion() string {
	if m.aws == nil {
		return ""
	}
	return m.aws.region
}

func tableTitleWithCount(name, scope string, count int) string {
	return tableTitleWithFilter(name, scope, count, "")
}

func tableTitleWithFilter(name, scope string, count int, filter string) string {
	title := name
	if scope != "" {
		title += titlePunctStyle.Render("(") + titleScopeStyle.Render(scope) + titlePunctStyle.Render(")")
	}
	title += titlePunctStyle.Render("[") + titleCountStyle.Render(fmt.Sprintf("%d", count)) + titlePunctStyle.Render("]")
	if filter != "" {
		title += " " + filterBadgeStyle.Render("</"+filter+">")
	}
	return title
}

func shortResourceTypeName(typeName string) string {
	if typeName == "" {
		return "resources"
	}
	parts := strings.Split(typeName, "::")
	if len(parts) == 0 {
		return typeName
	}
	return strings.ToLower(parts[len(parts)-1])
}

func (m model) shellHeader() tuishell.HeaderSpec {
	return tuishell.HeaderSpec{
		Fields: []tuishell.Field{
			{Label: "Scope", Value: m.headerContextValue()},
			{Label: "Credential", Value: m.headerCredentialValue()},
			{Label: "Account", Value: m.headerAccountValue()},
			{Label: "Region", Value: m.headerRegionValue()},
		},
		Actions: m.headerActions(),
		Logo:    []string{"▄▄▄  ▄     ", "█ █ ▀█  █▀▀", "█▀█ ▄█▄ ▄▄█"},
	}
}

func (m model) headerContextValue() string {
	if m.activeGroupScopeID != "" {
		return m.activeScopeDisplayAlias() + " [Group]"
	}
	if id := m.activeRegionScopeID(); id != "" {
		return resourceContextAlias(&m, id) + " [Region]"
	}
	if m.browseRegionScopeID != "" {
		return resourceContextAlias(&m, m.browseRegionScopeID) + " [Region]"
	}
	return "n/a"
}

func (m model) headerCredentialValue() string {
	if m.activeRegionScope != nil {
		id := string(m.activeRegionScope.context.CredentialID)
		if ctx, ok := m.contextIndex.Credentials[m.activeRegionScope.context.CredentialID]; ok {
			return firstNonEmpty(ctx.Alias, id) + " [" + credentialProviderLabel(ctx.Provider) + "]"
		}
		if id != "" {
			return id
		}
	}
	if m.activeGroupScopeID != "" && len(m.activeGroupMembers) > 0 {
		return pluralCount(m.groupDistinctCredentialCount(), "credential")
	}
	return "n/a"
}

func credentialProviderLabel(provider config.CredentialProviderKind) string {
	switch provider {
	case config.CredentialProviderSDKProfile:
		return "SDK"
	case config.CredentialProviderSSORegistration:
		return "SSO Registration"
	case config.CredentialProviderSSORole:
		return "SSO Role"
	case config.CredentialProviderAssumeRole:
		return "AssumeRole"
	default:
		return string(provider)
	}
}

func (m model) headerAccountValue() string {
	if m.activeGroupScopeID != "" && len(m.activeGroupMembers) > 0 {
		return pluralCount(m.groupDistinctAccountCount(), "account")
	}
	if m.aws == nil {
		return "n/a"
	}
	acct := firstNonEmpty(m.aws.accountName, m.aws.accountID)
	if acct == "" {
		return "n/a"
	}
	if m.aws.accountName != "" && m.aws.accountID != "" {
		return m.aws.accountName + " [" + m.aws.accountID + "]"
	}
	return acct
}

func (m model) headerRegionValue() string {
	if m.activeGroupScopeID != "" && len(m.activeGroupMembers) > 0 {
		return pluralCount(m.groupDistinctRegionCount(), "region")
	}
	if m.aws != nil && m.aws.region != "" {
		return m.aws.region
	}
	if m.activeRegionScope != nil && m.activeRegionScope.context.Region != "" {
		return m.activeRegionScope.context.Region
	}
	return "n/a"
}

func (m model) activeScopeDisplayAlias() string {
	if m.activeGroupScopeID != "" {
		return groupContextAlias(&m, m.activeGroupScopeID)
	}
	if id := m.activeRegionScopeID(); id != "" {
		return resourceContextAlias(&m, id)
	}
	return ""
}

func (m model) activeRegionScopeID() config.RegionScopeID {
	if m.activeRegionScope != nil {
		return m.activeRegionScope.id()
	}
	if m.activeTarget.Kind == config.ScopeKindRegion && m.activeTarget.ID != "" {
		return config.RegionScopeID(m.activeTarget.ID)
	}
	if m.browseRegionScopeID != "" {
		return m.browseRegionScopeID
	}
	return ""
}

func (m model) groupDistinctCredentialCount() int {
	values := make(map[string]struct{}, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		if member == nil {
			continue
		}
		if id := strings.TrimSpace(string(member.context.CredentialID)); id != "" {
			values[id] = struct{}{}
			continue
		}
		if id := strings.TrimSpace(string(member.credentialIdentity().CredentialID)); id != "" {
			values[id] = struct{}{}
		}
	}
	return len(values)
}

func (m model) groupDistinctAccountCount() int {
	values := make(map[string]struct{}, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		if member == nil {
			continue
		}
		identity := member.credentialIdentity()
		account := strings.TrimSpace(identity.AccountID)
		if account == "" {
			account = strings.TrimSpace(identity.AccountName)
		}
		if account != "" {
			values[account] = struct{}{}
		}
	}
	return len(values)
}

func (m model) groupDistinctRegionCount() int {
	values := make(map[string]struct{}, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		if member == nil {
			continue
		}
		if region := strings.TrimSpace(member.region()); region != "" {
			values[region] = struct{}{}
		}
	}
	return len(values)
}

func pluralCount(count int, noun string) string {
	if count == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

func (m model) headerActions() []string {
	var entries []headerAction
	for _, b := range m.activeHelpLayout().Header {
		h := b.Help()
		if h.Key == "" || h.Desc == "" || headerActionSkipped(h.Desc) {
			continue
		}
		entries = append(entries, headerAction{key: h.Key, desc: h.Desc})
	}
	return formatHeaderActions(entries)
}

type headerAction struct {
	key  string
	desc string
}

func formatHeaderActions(entries []headerAction) []string {
	labelWidth := 0
	for _, entry := range entries {
		labelWidth = max(labelWidth, lipgloss.Width(headerActionLabel(entry)))
	}
	labelStyle := hotkeyLabelStyle.Width(labelWidth).Align(lipgloss.Left)
	renderPair := func(entry headerAction) string {
		return labelStyle.Render(headerActionLabel(entry)) + " " + hotkeyDescStyle.Render(entry.desc)
	}
	pairs := make([]string, 0, len(entries))
	pairWidth := 0
	for _, entry := range entries {
		pair := renderPair(entry)
		pairs = append(pairs, pair)
		pairWidth = max(pairWidth, lipgloss.Width(pair))
	}
	pairStyle := lipgloss.NewStyle().Width(pairWidth).Align(lipgloss.Left)
	rows := make([]string, 0, 4)
	for i := 0; i < len(pairs) && len(rows) < 4; i += 2 {
		row := pairStyle.Render(pairs[i])
		if i+1 < len(pairs) {
			row = row + "   " + pairs[i+1]
		}
		rows = append(rows, row)
	}
	return rows
}

func headerActionLabel(entry headerAction) string {
	return "<" + entry.key + ">"
}

func headerActionSkipped(desc string) bool {
	switch desc {
	case "up", "down", "select", "back", "quit", "help", "command", "mark", "range", "clear marks", "filter", "move up", "move down", "scroll":
		return true
	default:
		return false
	}
}

// headerView renders the k9s-style breadcrumb bar from the active display scope
// (m.aws). Only populated segments show; a nil session renders just the "a1s"
// badge. Deriving from m.aws keeps the scope single-sourced: there is no
// separate breadcrumb to drift.
func (m model) headerView() string {
	segments := make([]string, 0, 4)
	if m.aws != nil {
		if m.aws.roleName != "" {
			acct := m.aws.accountName
			if acct == "" {
				acct = m.aws.accountID
			}
			segments = append(segments, crumbStyle.Render(m.aws.roleName+" @ "+acct))
		}
		if m.aws.region != "" {
			segments = append(segments, crumbStyle.Render(m.aws.region))
		}
		if m.aws.typeName != "" {
			segments = append(segments, crumbStyle.Render(m.aws.typeName))
		}
	}

	crumb := strings.Join(segments, sepStyle.Render(" › "))
	if m.overlay != overlayNone {
		crumb = crumb + "  " + accentStyle.Render("["+overlayLabel(m.overlay)+"]")
	}

	left := headerLogoStyle.Render("a1s")
	line := left + " " + crumb

	// pad/truncate to width
	if lipgloss.Width(line) > m.width {
		return clearLinesToEnd(ansiTruncate(line, m.width))
	}
	return clearLinesToEnd(line)
}

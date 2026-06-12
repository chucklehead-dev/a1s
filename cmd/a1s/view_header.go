package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

func (m model) shellBodyTitle() string {
	// The fullscreen help overlay has its own dedicated title.
	if m.overlay == overlayHelp {
		return "Help"
	}
	// Centered-modal overlays over the resource list keep the LIST title on
	// the body border: the list stays visible behind the modal, whose own
	// frame carries the overlay's title.
	if m.overlay == overlaySaveExport || m.overlay == overlayColumns {
		return m.resourceListTitle()
	}
	// The related modal likewise keeps the title of whatever it covers:
	// the peek behind a chained modal, the detail view, or the list.
	if m.overlay == overlayRelated {
		switch {
		case len(m.peeks) > 0:
			return overlayLabel(overlayPeek)
		case m.state == screenResourceDetail:
			return m.resourceDetailTitle()
		default:
			return m.resourceListTitle()
		}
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
	case screenContextTable:
		return m.tableTitleWithCount(m.contexts.Table.Title(), "", m.contexts.Table.RowCount())
	default:
		return ""
	}
}

func (m model) resourceListTitle() string {
	count := len(m.browse.List.IDs)
	filter := strings.TrimSpace(m.browse.List.FilterQuery)
	if filter != "" {
		count = m.browse.List.MatchCount()
	}
	if m.aws == nil {
		return m.tableTitleWithFilter("resources", "", count, filter)
	}
	scope := m.activeScopeDisplayAlias()
	if scope == "" {
		scope = "resources"
	}
	typeName := strings.TrimSpace(m.aws.typeName)
	if typeName == "" {
		return m.tableTitleWithFilter(scope, "", count, filter)
	}
	return m.tableTitleWithFilter(shortResourceTypeName(typeName), scope, count, filter)
}

func (m model) resourceDetailTitle() string {
	details := m.resourceDetailTitleDetails()
	if details == "" {
		return "YAML"
	}
	title := "YAML" + m.styles.TitlePunct.Render("(") + m.styles.TitleScope.Render(details) + m.styles.TitlePunct.Render(")")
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
	ref := m.browse.Detail.Ref(m.browseScope())
	if ref.Identifier == "" {
		return ""
	}
	origin := m.originForScope(ref.Scope)
	scope := firstNonEmpty(origin.Context, m.activeScopeDisplayAlias(), ref.Scope.CacheKey(), "n/a")
	return strings.Join([]string{scope, ref.Identifier}, "/")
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

func (m model) tableTitleWithCount(name, scope string, count int) string {
	return m.tableTitleWithFilter(name, scope, count, "")
}

func (m model) tableTitleWithFilter(name, scope string, count int, filter string) string {
	title := name
	if scope != "" {
		title += m.styles.TitlePunct.Render("(") + m.styles.TitleScope.Render(scope) + m.styles.TitlePunct.Render(")")
	}
	title += m.styles.TitlePunct.Render("[") + m.styles.TitleCount.Render(fmt.Sprintf("%d", count)) + m.styles.TitlePunct.Render("]")
	if filter != "" {
		title += " " + m.styles.FilterBadge.Render("</"+filter+">")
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
	scope := m.headerContextValue()
	if m.readOnly {
		// Subtle session-wide read-only indicator next to the scope context.
		scope += " [RO]"
	}
	return tuishell.HeaderSpec{
		Fields: []tuishell.Field{
			{Label: "Scope", Value: scope},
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
		id := string(m.activeRegionScope.Context.CredentialID)
		if ctx, ok := m.contexts.Index.Credentials[m.activeRegionScope.Context.CredentialID]; ok {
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
	if m.activeRegionScope != nil && m.activeRegionScope.Context.Region != "" {
		return m.activeRegionScope.Context.Region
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
		return m.activeRegionScope.ID()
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
		if id := strings.TrimSpace(string(member.Context.CredentialID)); id != "" {
			values[id] = struct{}{}
			continue
		}
		if id := strings.TrimSpace(string(member.CredentialIdentity().CredentialID)); id != "" {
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
		identity := member.CredentialIdentity()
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
		if region := strings.TrimSpace(member.Region()); region != "" {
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
	return m.formatHeaderActions(entries)
}

type headerAction struct {
	key  string
	desc string
}

func (m model) formatHeaderActions(entries []headerAction) []string {
	labelWidth := 0
	for _, entry := range entries {
		labelWidth = max(labelWidth, lipgloss.Width(headerActionLabel(entry)))
	}
	labelStyle := m.styles.HotkeyLabel.Width(labelWidth).Align(lipgloss.Left)
	renderPair := func(entry headerAction) string {
		return labelStyle.Render(headerActionLabel(entry)) + " " + m.styles.HotkeyDesc.Render(entry.desc)
	}
	pairs := make([]string, 0, len(entries))
	pairWidth := 0
	for _, entry := range entries {
		pair := renderPair(entry)
		pairs = append(pairs, pair)
		pairWidth = max(pairWidth, lipgloss.Width(pair))
	}

	const rows = tuishell.HeaderHeight // the action grid is the header's height
	const colGap = 3
	// Width-adaptive column count, never more than the entries need.
	needed := (len(pairs) + rows - 1) / rows
	cols := min(needed, m.headerActionColumns(pairWidth, colGap))

	// COLUMN-MAJOR fill: column c holds pairs[c*rows : c*rows+rows]. Callers
	// order entries by priority (context-specific first), so the rightmost,
	// lowest-priority columns are the ones that drop when the terminal is too
	// narrow for all of them. Every column is left-aligned to a shared width.
	colStyle := lipgloss.NewStyle().Width(pairWidth).Align(lipgloss.Left)
	out := make([]string, 0, rows)
	for r := 0; r < rows; r++ {
		cells := make([]string, 0, cols)
		for c := 0; c < cols; c++ {
			if idx := c*rows + r; idx < len(pairs) {
				cells = append(cells, colStyle.Render(pairs[idx]))
			}
		}
		if len(cells) > 0 {
			out = append(out, strings.TrimRight(strings.Join(cells, strings.Repeat(" ", colGap)), " "))
		}
	}
	return out
}

// headerActionColumns chooses how many columns of width pairWidth (+ gap) fit in
// the header's action budget, clamped to [1, 3].
func (m model) headerActionColumns(pairWidth, gap int) int {
	const maxCols = 3
	if pairWidth <= 0 {
		return 1
	}
	cols := (tuishell.ActionWidth(m.width) + gap) / (pairWidth + gap)
	if cols < 1 {
		return 1
	}
	if cols > maxCols {
		return maxCols
	}
	return cols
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

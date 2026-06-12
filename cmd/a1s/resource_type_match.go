package main

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/list"

	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
)

func (s *resourceTypeScreen) promptCompletions(m *model, text string) []tuiprompt.Completion {
	fields := strings.Fields(text)
	if len(fields) > 0 && fields[0] == "alias" {
		return s.aliasCommandCompletions(m, text, fields)
	}
	if len(fields) > 0 && (fields[0] == "theme" || fields[0] == "skin") {
		return themeCommandCompletions(m, text, fields)
	}
	if len(fields) > 0 && fields[0] == "accent" {
		return accentCommandCompletions(text, fields)
	}
	if len(fields) == 0 || (len(fields) == 1 && !strings.HasSuffix(text, " ")) {
		prefix := ""
		if len(fields) == 1 {
			prefix = fields[0]
		}
		return s.firstTokenCompletions(prefix)
	}
	if len(fields) > 2 {
		return nil
	}
	typeToken := fields[0]
	if _, ok := s.resolveResourceTypeToken(m, typeToken); !ok {
		return nil
	}
	targetPrefix := ""
	if len(fields) == 2 {
		targetPrefix = fields[1]
	}
	aliases := make([]string, 0, len(m.contexts.Index.ScopeAliases))
	for alias := range m.contexts.Index.ScopeAliases {
		if completionMatches(alias, targetPrefix) {
			aliases = append(aliases, alias)
		}
	}
	sort.Strings(aliases)
	out := make([]tuiprompt.Completion, 0, len(aliases))
	for _, alias := range aliases {
		out = append(out, tuiprompt.Completion{Value: typeToken + " " + alias})
	}
	return out
}

func (s *resourceTypeScreen) aliasCommandCompletions(m *model, text string, fields []string) []tuiprompt.Completion {
	if len(fields) == 0 || len(fields) > 3 {
		return nil
	}
	if len(fields) == 1 && !strings.HasSuffix(text, " ") {
		if hasCompletionPrefix("alias", fields[0]) {
			return []tuiprompt.Completion{{Value: "alias"}}
		}
		return nil
	}
	if len(fields) < 2 || (len(fields) == 2 && !strings.HasSuffix(text, " ")) {
		return nil
	}
	alias := fields[1]
	typePrefix := ""
	if len(fields) == 3 {
		typePrefix = fields[2]
	}
	values := make([]string, 0)
	add := func(value string) {
		if value == "" || !completionMatches(value, typePrefix) {
			return
		}
		for _, existing := range values {
			if existing == value {
				return
			}
		}
		values = append(values, value)
	}
	for _, item := range s.items {
		if rt, ok := item.(resourceTypeItem); ok {
			add(rt.typeName)
			for _, existingAlias := range rt.aliases {
				add(existingAlias)
			}
		}
	}
	sort.Strings(values)
	out := make([]tuiprompt.Completion, 0, len(values))
	for _, value := range values {
		out = append(out, tuiprompt.Completion{Value: "alias " + alias + " " + value})
	}
	return out
}

// themeCommandCompletions completes the :theme/:skin second token from the
// available skins (built-ins plus the user themes/ directory), preserving
// whichever command spelling was typed.
func themeCommandCompletions(m *model, text string, fields []string) []tuiprompt.Completion {
	if len(fields) > 2 {
		return nil
	}
	if len(fields) == 1 && !strings.HasSuffix(text, " ") {
		return []tuiprompt.Completion{{Value: fields[0]}}
	}
	prefix := ""
	if len(fields) == 2 {
		prefix = fields[1]
	}
	var out []tuiprompt.Completion
	for _, name := range availableSkinNames(themesDirForStore(m.store)) {
		if completionMatches(name, prefix) {
			out = append(out, tuiprompt.Completion{Value: fields[0] + " " + name})
		}
	}
	return out
}

// accentCommandCompletions completes the :accent second token. Colors are
// freeform (ANSI index or hex), so only the "none" clear token completes.
func accentCommandCompletions(text string, fields []string) []tuiprompt.Completion {
	if len(fields) > 2 {
		return nil
	}
	if len(fields) == 1 && !strings.HasSuffix(text, " ") {
		return []tuiprompt.Completion{{Value: fields[0]}}
	}
	prefix := ""
	if len(fields) == 2 {
		prefix = fields[1]
	}
	if completionMatches("none", prefix) {
		return []tuiprompt.Completion{{Value: fields[0] + " none"}}
	}
	return nil
}

func (s *resourceTypeScreen) firstTokenCompletions(prefix string) []tuiprompt.Completion {
	matches := s.firstTokenMatches(prefix)
	out := make([]tuiprompt.Completion, 0, len(matches))
	seen := make(map[string]struct{}, len(matches))
	for _, match := range matches {
		if _, ok := seen[match.value]; ok {
			continue
		}
		seen[match.value] = struct{}{}
		out = append(out, tuiprompt.Completion{Value: match.value})
	}
	return out
}

func (s *resourceTypeScreen) visibleItems(text string) []list.Item {
	query := strings.TrimSpace(text)
	if query == "" {
		return append([]list.Item(nil), s.items...)
	}
	if len(strings.Fields(query)) > 1 {
		return nil
	}
	matches := s.firstTokenMatches(query)
	out := make([]list.Item, 0, len(matches))
	seen := make(map[string]struct{}, len(matches))
	for _, match := range matches {
		key := firstTokenItemKey(match.item)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, match.item)
	}
	return out
}

const (
	firstTokenCommandTitleRank = iota
	firstTokenKnownAliasRank
	firstTokenSegmentRank
	firstTokenFullTypeRank
)

type firstTokenMatch struct {
	item     list.Item
	value    string
	rank     int
	shortest int
	sortKey  string
	sortKey2 string
	itemKey  string
	valueKey string
}

func (s *resourceTypeScreen) firstTokenMatches(prefix string) []firstTokenMatch {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return s.emptyFirstTokenMatches()
	}
	matches := commandFirstTokenMatches(prefix)
	matches = append(matches, s.aliasFirstTokenMatches(prefix)...)
	matches = append(matches, s.segmentFirstTokenMatches(prefix)...)
	matches = append(matches, s.fullTypeFirstTokenMatches(prefix)...)
	sortFirstTokenMatches(matches)
	return matches
}

// commandFirstTokenMatches matches built-in command titles and aliases.
func commandFirstTokenMatches(prefix string) []firstTokenMatch {
	var matches []firstTokenMatch
	for _, item := range commandPaletteItems(nil) {
		cmd, ok := item.(commandPaletteItem)
		if !ok {
			continue
		}
		if hasCompletionPrefix(cmd.title, prefix) {
			matches = append(matches, newFirstTokenMatch(item, cmd.title, firstTokenCommandTitleRank, cmd.title, cmd.title))
		}
		for _, alias := range cmd.aliases {
			if hasCompletionPrefix(alias, prefix) {
				matches = append(matches, newFirstTokenMatch(item, alias, firstTokenKnownAliasRank, alias, cmd.title))
			}
		}
	}
	return matches
}

// aliasFirstTokenMatches matches configured resource-type aliases.
func (s *resourceTypeScreen) aliasFirstTokenMatches(prefix string) []firstTokenMatch {
	var matches []firstTokenMatch
	for _, item := range s.items {
		rt, ok := item.(resourceTypeItem)
		if !ok {
			continue
		}
		for _, alias := range rt.aliases {
			if hasCompletionPrefix(alias, prefix) {
				matches = append(matches, newFirstTokenMatch(item, alias, firstTokenKnownAliasRank, alias, rt.typeName))
			}
		}
	}
	return matches
}

// segmentFirstTokenMatches matches the rightmost segment of each type name
// (e.g. "Bucket" for AWS::S3::Bucket).
func (s *resourceTypeScreen) segmentFirstTokenMatches(prefix string) []firstTokenMatch {
	var matches []firstTokenMatch
	for _, item := range s.items {
		rt, ok := item.(resourceTypeItem)
		if !ok {
			continue
		}
		segment := rightmostResourceTypeSegment(rt.typeName)
		if completionMatches(segment, prefix) {
			matches = append(matches, newFirstTokenMatch(item, rt.typeName, firstTokenSegmentRank, segment, rt.typeName))
		}
	}
	return matches
}

// fullTypeFirstTokenMatches matches the full CloudFormation type name.
func (s *resourceTypeScreen) fullTypeFirstTokenMatches(prefix string) []firstTokenMatch {
	var matches []firstTokenMatch
	for _, item := range s.items {
		rt, ok := item.(resourceTypeItem)
		if !ok {
			continue
		}
		if completionMatches(rt.typeName, prefix) {
			matches = append(matches, newFirstTokenMatch(item, rt.typeName, firstTokenFullTypeRank, rt.typeName, rt.typeName))
		}
	}
	return matches
}

func sortFirstTokenMatches(matches []firstTokenMatch) {
	sort.SliceStable(matches, func(i, j int) bool {
		return firstTokenMatchLess(matches[i], matches[j])
	})
}

func firstTokenMatchLess(a, b firstTokenMatch) bool {
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	if a.shortest != b.shortest {
		return a.shortest < b.shortest
	}
	if a.sortKey != b.sortKey {
		return a.sortKey < b.sortKey
	}
	if a.sortKey2 != b.sortKey2 {
		return a.sortKey2 < b.sortKey2
	}
	if a.itemKey != b.itemKey {
		return a.itemKey < b.itemKey
	}
	return a.valueKey < b.valueKey
}

func (s *resourceTypeScreen) emptyFirstTokenMatches() []firstTokenMatch {
	var matches []firstTokenMatch
	for _, item := range commandPaletteItems(nil) {
		cmd, ok := item.(commandPaletteItem)
		if !ok {
			continue
		}
		matches = append(matches, newFirstTokenMatch(item, cmd.title, firstTokenCommandTitleRank, cmd.title, cmd.title))
		for _, alias := range cmd.aliases {
			matches = append(matches, newFirstTokenMatch(item, alias, firstTokenKnownAliasRank, alias, cmd.title))
		}
	}
	for _, item := range s.items {
		rt, ok := item.(resourceTypeItem)
		if !ok {
			continue
		}
		matches = append(matches, newFirstTokenMatch(item, rt.typeName, firstTokenSegmentRank, rt.typeName, rt.typeName))
		for _, alias := range rt.aliases {
			matches = append(matches, newFirstTokenMatch(item, alias, firstTokenKnownAliasRank, alias, rt.typeName))
		}
	}
	return matches
}

func newFirstTokenMatch(item list.Item, value string, rank int, sortKey, sortKey2 string) firstTokenMatch {
	return firstTokenMatch{
		item:     item,
		value:    value,
		rank:     rank,
		shortest: len(value),
		sortKey:  strings.ToLower(sortKey),
		sortKey2: strings.ToLower(sortKey2),
		itemKey:  firstTokenItemKey(item),
		valueKey: strings.ToLower(value),
	}
}

func firstTokenItemKey(item list.Item) string {
	switch it := item.(type) {
	case commandPaletteItem:
		return "command:" + it.command
	case resourceTypeItem:
		return "type:" + it.typeName
	default:
		return item.FilterValue()
	}
}

func rightmostResourceTypeSegment(typeName string) string {
	if i := strings.LastIndex(typeName, "::"); i >= 0 {
		return typeName[i+2:]
	}
	return typeName
}

func (s *resourceTypeScreen) selectedItem() list.Item {
	items := s.visibleItems(s.prompt.Value())
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func hasCompletionPrefix(value, prefix string) bool {
	return strings.HasPrefix(strings.ToLower(value), strings.ToLower(prefix))
}

func completionMatches(value, query string) bool {
	query = strings.TrimSpace(query)
	if query == "" || hasCompletionPrefix(value, query) {
		return true
	}
	return len(list.UnsortedFilter(query, []string{value})) > 0
}

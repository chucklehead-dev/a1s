package main

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/list"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type commandPaletteIntentKind int

const (
	commandPaletteNoIntent commandPaletteIntentKind = iota
	commandPaletteBuiltInIntent
	commandPaletteTargetIntent
	commandPaletteCreateAliasIntent
	commandPaletteErrorIntent
)

type commandPaletteIntent struct {
	kind     commandPaletteIntentKind
	command  string
	typeName string
	alias    string
	target   config.ScopeRef
	status   string
}

func (s *resourceTypeScreen) resolveCommandText(m *model, text string) commandPaletteIntent {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return commandPaletteIntent{kind: commandPaletteNoIntent}
	}
	if fields[0] == "alias" {
		return s.resolveCreateAliasCommand(m, fields)
	}
	if len(fields) == 1 {
		if command, ok := builtinCommandByAlias(fields[0]); ok {
			return commandPaletteIntent{kind: commandPaletteBuiltInIntent, command: command}
		}
		return commandPaletteIntent{kind: commandPaletteNoIntent}
	}
	if len(fields) > 2 {
		return commandPaletteIntent{
			kind:   commandPaletteErrorIntent,
			status: "⚠ resource command expects: <resource-type-or-alias> <scope-alias>",
		}
	}
	typeName, ok := s.resolveResourceTypeToken(m, fields[0])
	if !ok {
		return commandPaletteIntent{
			kind:   commandPaletteErrorIntent,
			status: "⚠ unknown resource type or alias: " + fields[0],
		}
	}
	ref, ok := m.contextIndex.ScopeByAlias(fields[1])
	if !ok {
		return commandPaletteIntent{
			kind:   commandPaletteErrorIntent,
			status: "⚠ unknown scope alias: " + fields[1],
		}
	}
	return commandPaletteIntent{kind: commandPaletteTargetIntent, typeName: typeName, target: ref}
}

func (s *resourceTypeScreen) resolveCreateAliasCommand(m *model, fields []string) commandPaletteIntent {
	if len(fields) < 2 || len(fields) > 3 {
		return commandPaletteIntent{
			kind:   commandPaletteErrorIntent,
			status: aliasCommandUsage(),
		}
	}
	alias := strings.TrimSpace(fields[1])
	if alias == "" {
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ resource type alias is required"}
	}
	if _, ok := builtinCommandByAlias(alias); ok {
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ resource type alias conflicts with built-in command: " + alias}
	}
	if _, ok := m.contextIndex.ResourceTypeByAlias(alias); ok {
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ resource type alias already exists: " + alias}
	}
	if _, ok := s.resolveResourceTypeToken(m, alias); ok {
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ resource type alias conflicts with resource type: " + alias}
	}
	typeName := ""
	if len(fields) == 2 {
		var ok bool
		typeName, ok = currentResourceListType(m)
		if !ok {
			return commandPaletteIntent{kind: commandPaletteErrorIntent, status: aliasCommandUsage()}
		}
	} else {
		var ok bool
		typeName, ok = s.resolveResourceTypeToken(m, fields[2])
		if !ok {
			return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ unknown resource type or alias: " + fields[2]}
		}
	}
	return commandPaletteIntent{kind: commandPaletteCreateAliasIntent, alias: alias, typeName: typeName}
}

func currentResourceListType(m *model) (string, bool) {
	if m == nil || m.state != screenResourceList || m.aws == nil {
		return "", false
	}
	typeName := strings.TrimSpace(m.aws.typeName)
	return typeName, typeName != ""
}

func aliasCommandUsage() string {
	return "⚠ alias command expects: alias <alias> [<resource-type-or-alias>]"
}

type commandPaletteItem struct {
	command string
	title   string
	aliases []string
}

func (i commandPaletteItem) Title() string       { return i.title }
func (i commandPaletteItem) Description() string { return strings.Join(i.aliases, ", ") }
func (i commandPaletteItem) FilterValue() string {
	values := append([]string{i.title}, i.aliases...)
	return strings.Join(values, " ")
}

func commandPaletteItems(resourceTypes []list.Item) []list.Item {
	commands := []commandPaletteItem{
		{command: "credentials", title: "credentials", aliases: []string{"creds"}},
		{command: "scope", title: "scope", aliases: []string{"scopes"}},
		{command: "aliases", title: "aliases"},
		{command: "alias", title: "alias"},
		{command: "q!", title: "q!"},
	}
	out := make([]list.Item, 0, len(commands)+len(resourceTypes))
	for _, item := range commands {
		out = append(out, item)
	}
	return append(out, resourceTypes...)
}

func (s *resourceTypeScreen) resolveResourceTypeToken(m *model, token string) (string, bool) {
	if typeName, ok := m.contextIndex.ResourceTypeByAlias(token); ok {
		return typeName, true
	}
	for _, item := range s.items {
		rt, ok := item.(resourceTypeItem)
		if !ok {
			continue
		}
		if rt.typeName == token {
			return rt.typeName, true
		}
		for _, alias := range rt.aliases {
			if alias == token {
				return rt.typeName, true
			}
		}
	}
	return "", false
}

func resourceTypeItemsWithAliases(items []list.Item, aliases map[string]string) []list.Item {
	if len(aliases) == 0 {
		return items
	}
	byType := make(map[string][]string)
	aliasNames := make([]string, 0, len(aliases))
	for alias, typeName := range aliases {
		byType[typeName] = append(byType[typeName], alias)
		aliasNames = append(aliasNames, alias)
	}
	for typeName := range byType {
		sort.Strings(byType[typeName])
	}
	out := make([]list.Item, 0, len(items)+len(aliasNames))
	seenTypes := make(map[string]struct{}, len(items))
	for _, item := range items {
		rt, ok := item.(resourceTypeItem)
		if !ok {
			out = append(out, item)
			continue
		}
		rt.aliases = byType[rt.typeName]
		seenTypes[rt.typeName] = struct{}{}
		out = append(out, rt)
	}
	sort.Strings(aliasNames)
	for _, alias := range aliasNames {
		typeName := aliases[alias]
		if _, ok := seenTypes[typeName]; ok {
			continue
		}
		out = append(out, resourceTypeItem{typeName: typeName, aliases: byType[typeName]})
		seenTypes[typeName] = struct{}{}
	}
	return out
}

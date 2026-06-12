package main

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// builtinCommand declares one first-token built-in command. builtinCommands is
// the single vocabulary site: the reserved-alias namespace
// (builtinCommandAliases), alias resolution (builtinCommandByAlias), the
// palette rows (commandPaletteItems), prompt resolution (resolveCommandText),
// and palette dispatch (runBuiltInCommand) all derive from it. Adding a command
// means adding one entry here.
type builtinCommand struct {
	name    string   // canonical name; also the palette title
	aliases []string // accepted alternate spellings (name itself always resolves)
	// resolve, when set, owns the command's argument grammar: it is consulted
	// for ANY field count, before the resource-type parse. Commands without it
	// resolve as a plain built-in intent only when typed alone; extra tokens
	// fall through to resource parsing (so "creds x" stays an unknown-type
	// error, exactly as before the table existed).
	resolve func(s *resourceTypeScreen, m *model, fields []string) commandPaletteIntent
	// run executes the command when dispatched from the palette list or a
	// resolved built-in intent.
	run func(m *model) tea.Cmd
}

// Populated in init() rather than a var literal because the alias command's
// resolve closure reaches resolveCreateAliasCommand, which consults
// builtinCommandByAlias, which reads this slice — the same static
// initialization cycle screenRegistry documents in registry.go; an assignment
// statement is exempt from the compiler's cycle analysis.
var builtinCommands []builtinCommand

func init() {
	builtinCommands = []builtinCommand{
		{
			name:    "credentials",
			aliases: []string{"creds"},
			run:     func(m *model) tea.Cmd { return m.openContextTable(contexts.TableCredentials) },
		},
		{
			name:    "scope",
			aliases: []string{"scopes"},
			run:     func(m *model) tea.Cmd { return m.openContextTable(contexts.TableResources) },
		},
		{
			name: "aliases",
			run:  func(m *model) tea.Cmd { return m.openContextTable(contexts.TableAliases) },
		},
		{
			// The full known-type catalogue: description, status, mutability,
			// and supported operations, Faint where a type is enabled nowhere in
			// the active scope. Enter selects the type as active.
			name: "types",
			run:  func(m *model) tea.Cmd { return m.openContextTable(contexts.TableTypes) },
		},
		{
			// The scope change watch's companion: the event pane in
			// scope-wide CloudTrail mode, clearing the "N changes" badge.
			name: "changes",
			run:  func(m *model) tea.Cmd { return m.openScopeChanges() },
		},
		{
			// The watch's second companion: the event pane on the active
			// scope's CloudWatch alarm-state-transition history. Does NOT
			// clear the "▲ N alarms" badge — that is current state, re-polled
			// on the watch cadence, and clears itself on recovery.
			name: "alarms",
			run:  func(m *model) tea.Cmd { return m.openScopeAlarms() },
		},
		{
			name: "alias",
			resolve: func(s *resourceTypeScreen, m *model, fields []string) commandPaletteIntent {
				return s.resolveCreateAliasCommand(m, fields)
			},
			// Selecting the bare palette row can't supply arguments; show usage.
			run: func(m *model) tea.Cmd {
				m.status = aliasCommandUsage()
				return nil
			},
		},
		{
			name:    "theme",
			aliases: []string{"skin"},
			resolve: func(s *resourceTypeScreen, m *model, fields []string) commandPaletteIntent {
				return resolveThemeCommand(m, fields)
			},
			// Selecting the bare palette row can't supply a name; list the
			// available skins instead.
			run: func(m *model) tea.Cmd {
				m.status = themeCommandUsage(m)
				return nil
			},
		},
		{
			// The active target's accent override (:accent <color>, :accent
			// none): writes the scope's OWN accent in config and applies it
			// to the live theme, the interactive twin of the accent: field.
			name: "accent",
			resolve: func(s *resourceTypeScreen, m *model, fields []string) commandPaletteIntent {
				return resolveAccentCommand(m, fields)
			},
			// Selecting the bare palette row can't supply a color; show the
			// active target's current accent and usage instead.
			run: func(m *model) tea.Cmd {
				m.status = accentCommandUsage(m)
				return nil
			},
		},
		{
			name: "metrics",
			resolve: func(s *resourceTypeScreen, m *model, fields []string) commandPaletteIntent {
				return resolveMetricsCommand(m, fields)
			},
			// Selecting the bare palette row can't supply a name; list the
			// configured custom views instead.
			run: func(m *model) tea.Cmd {
				m.status = metricsCommandUsage(m)
				return nil
			},
		},
		{
			name: "q!",
			run:  func(m *model) tea.Cmd { return tea.Quit },
		},
	}
}

// builtinCommandAliases returns every reserved first-token spelling in
// declaration order; config.ScopeIndex treats these as the reserved namespace
// resource-type aliases must not shadow.
func builtinCommandAliases() []string {
	out := make([]string, 0, len(builtinCommands)*2)
	for _, c := range builtinCommands {
		out = append(out, c.name)
		out = append(out, c.aliases...)
	}
	return out
}

// builtinCommandByAlias resolves a first token to its command declaration.
func builtinCommandByAlias(alias string) (builtinCommand, bool) {
	for _, c := range builtinCommands {
		if alias == c.name {
			return c, true
		}
		for _, a := range c.aliases {
			if alias == a {
				return c, true
			}
		}
	}
	return builtinCommand{}, false
}

type commandPaletteIntentKind int

const (
	commandPaletteNoIntent commandPaletteIntentKind = iota
	commandPaletteBuiltInIntent
	commandPaletteTargetIntent
	commandPaletteCreateAliasIntent
	commandPaletteThemeIntent
	commandPaletteMetricsIntent
	commandPaletteAccentIntent
	commandPaletteErrorIntent
)

type commandPaletteIntent struct {
	kind        commandPaletteIntentKind
	command     string
	typeName    string
	alias       string
	skin        string
	metricsView string
	accent      string // the validated color for an accent intent; "" clears
	target      config.ScopeRef
	status      string
}

func (s *resourceTypeScreen) resolveCommandText(m *model, text string) commandPaletteIntent {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return commandPaletteIntent{kind: commandPaletteNoIntent}
	}
	if cmd, ok := builtinCommandByAlias(fields[0]); ok {
		if cmd.resolve != nil {
			return cmd.resolve(s, m, fields)
		}
		if len(fields) == 1 {
			return commandPaletteIntent{kind: commandPaletteBuiltInIntent, command: cmd.name}
		}
		// Extra tokens after a no-arg built-in fall through to resource parsing.
	}
	if len(fields) == 1 {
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
	ref, ok := m.contexts.Index.ScopeByAlias(fields[1])
	if !ok {
		return commandPaletteIntent{
			kind:   commandPaletteErrorIntent,
			status: "⚠ unknown scope alias: " + fields[1],
		}
	}
	// Tag-scope aliases share the target namespace but are not per-type
	// targets in v1: a tag scope opens its mixed tag-query results, never a
	// `<type> <scope>` table.
	if ref.Kind == config.ScopeKindTag {
		return commandPaletteIntent{
			kind:   commandPaletteErrorIntent,
			status: "⚠ " + fields[1] + " is a tag scope and cannot be browsed by resource type",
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
	// The shared namespace rules (empty/reserved/duplicate) live in
	// contexts.ValidateResourceTypeAlias so this path and the aliases-table
	// editor cannot drift; the alias-shadows-a-type check stays palette-side
	// because only this screen holds the full type list.
	if errMsg := contexts.ValidateResourceTypeAlias(alias, typeName, "", builtinCommandAliases(), m.contexts.Index); errMsg != "" {
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: errMsg}
	}
	if _, ok := s.resolveResourceTypeToken(m, alias); ok {
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ resource type alias conflicts with resource type: " + alias}
	}
	return commandPaletteIntent{kind: commandPaletteCreateAliasIntent, alias: alias, typeName: typeName}
}

// resolveThemeCommand owns the theme/skin argument grammar: bare lists the
// available skins, one argument switches, more is an error.
func resolveThemeCommand(m *model, fields []string) commandPaletteIntent {
	switch len(fields) {
	case 1:
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: themeCommandUsage(m)}
	case 2:
		return commandPaletteIntent{kind: commandPaletteThemeIntent, skin: fields[1]}
	default:
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ theme command expects: theme <skin-name>"}
	}
}

// themeCommandUsage doubles as the :theme listing — the available skins are
// the built-ins plus the user themes/ directory.
func themeCommandUsage(m *model) string {
	return "theme <name> — available: " + strings.Join(availableSkinNames(themesDirForStore(m.store)), ", ")
}

// resolveAccentCommand owns the :accent argument grammar: bare shows the
// active target's current accent and usage, "none" clears, one color sets,
// more is an error. Color validation happens at resolution so an invalid
// color rejects the command before anything is persisted — deliberately
// stricter than the config file path, where invalid accents are silently
// ignored at activation.
func resolveAccentCommand(m *model, fields []string) commandPaletteIntent {
	switch len(fields) {
	case 1:
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: accentCommandUsage(m)}
	case 2:
		if fields[1] == "none" {
			return commandPaletteIntent{kind: commandPaletteAccentIntent}
		}
		if theme.ValidColor(fields[1]) == "" {
			return commandPaletteIntent{
				kind:   commandPaletteErrorIntent,
				status: "⚠ invalid accent color: " + fields[1] + " — use an ANSI index (\"208\") or hex (\"#d20f39\"), or none to clear",
			}
		}
		return commandPaletteIntent{kind: commandPaletteAccentIntent, accent: fields[1]}
	default:
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ accent command expects: accent <color>|none"}
	}
}

// accentCommandUsage doubles as the bare :accent listing — the active
// target's own accent (not the credential fallback), or the activation
// prerequisite when nothing is active.
func accentCommandUsage(m *model) string {
	ref, alias, ok := m.activeAccentTarget()
	if !ok {
		return "accent <color>|none — no active scope (activate a region or group scope first)"
	}
	current := m.targetOwnAccent(ref)
	if current == "" {
		current = "none"
	}
	return "accent <color>|none — " + alias + " accent: " + current
}

// resolveMetricsCommand owns the :metrics argument grammar (mirrors :theme):
// bare lists the configured custom views, one argument opens that view, more is
// an error.
func resolveMetricsCommand(m *model, fields []string) commandPaletteIntent {
	switch len(fields) {
	case 1:
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: metricsCommandUsage(m)}
	case 2:
		return commandPaletteIntent{kind: commandPaletteMetricsIntent, metricsView: fields[1]}
	default:
		return commandPaletteIntent{kind: commandPaletteErrorIntent, status: "⚠ metrics command expects: metrics <view-name>"}
	}
}

// metricsCommandUsage doubles as the :metrics listing — the configured custom
// view names. With none configured it says so.
func metricsCommandUsage(m *model) string {
	names := m.metricsCatalog().CustomNames()
	if len(names) == 0 {
		return "metrics <name> — no custom metric views configured (add metrics.custom in config.yaml)"
	}
	return "metrics <name> — available: " + strings.Join(names, ", ")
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
	out := make([]list.Item, 0, len(builtinCommands)+len(resourceTypes))
	for _, c := range builtinCommands {
		out = append(out, commandPaletteItem{command: c.name, title: c.name, aliases: c.aliases})
	}
	return append(out, resourceTypes...)
}

func (s *resourceTypeScreen) resolveResourceTypeToken(m *model, token string) (string, bool) {
	if typeName, ok := m.contexts.Index.ResourceTypeByAlias(token); ok {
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

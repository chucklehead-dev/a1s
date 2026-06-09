package main

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
)

// keyMap holds the global key bindings. It implements help.KeyMap so the footer
// can render context-appropriate help.
type keyMap struct {
	Up       key.Binding
	Down     key.Binding
	Select   key.Binding
	Back     key.Binding
	Filter   key.Binding // ':' jump to command palette
	Refresh  key.Binding // 'ctrl+r' refresh active screen
	Columns  key.Binding // 'c' column picker
	Actions  key.Binding // retained for stale config validation; no default binding
	Errors   key.Binding // 'E' grouped listing error table
	Prefetch key.Binding // 'P' prefetch all resource pages/details
	Create   key.Binding // '+' create a resource (list only)
	Edit     key.Binding // 'e' edit/update the active resource (list or detail)
	Delete   key.Binding // 'ctrl+d' delete the selected resource (list or detail)
	Save     key.Binding // 'ctrl+s' save/export current resource list
	Help     key.Binding // '?' toggle full help
	Quit     key.Binding // retained for stale config validation; no default binding
}

func defaultKeyMap() keyMap {
	return keyMap{
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑/k", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓/j", "down"),
		),
		Select: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "select"),
		),
		Back: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "back"),
		),
		Filter: key.NewBinding(
			key.WithKeys(":"),
			key.WithHelp(":", "command"),
		),
		Refresh: key.NewBinding(
			key.WithKeys("ctrl+r"),
			key.WithHelp("ctrl+r", "refresh"),
		),
		Columns: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "columns"),
		),
		Errors: key.NewBinding(
			key.WithKeys("E"),
			key.WithHelp("E", "errors"),
		),
		Prefetch: key.NewBinding(
			key.WithKeys("P"),
			key.WithHelp("shift+p", "prefetch"),
		),
		Create: key.NewBinding(
			key.WithKeys("+"),
			key.WithHelp("+", "create"),
		),
		Edit: key.NewBinding(
			key.WithKeys("e"),
			key.WithHelp("e", "edit"),
		),
		Delete: key.NewBinding(
			key.WithKeys("ctrl+d"),
			key.WithHelp("ctrl+d", "delete"),
		),
		Save: key.NewBinding(
			key.WithKeys("ctrl+s"),
			key.WithHelp("ctrl+s", "save"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
	}
}

// rebindableActions is the action-name vocabulary config writers target (see
// config.Config.Keybindings). It is the single source of truth for both the
// override application (withOverrides, via bindingFor) and the startup validator
// (validateKeybindings), so the two can't drift.
//
// Only actions whose dispatch actually consults the keyMap via key.Matches are
// listed: the global hotkeys handleGlobalKeys honors, plus refresh (matched in
// the list/detail screens). Deliberately omitted — up/down (owned by the bubbles
// list/table's own keymap) and select/back (enter/esc, dispatched as literals and
// entangled with the list's filter handling). Listing those would rebind only the
// help hint, not the behaviour — a misleading no-op — so they are not overridable.
var rebindableActions = []string{
	"filter", "refresh", "columns", "errors", "prefetch", "create", "edit", "delete", "save", "help",
}

func builtinCommandAliases() []string {
	return []string{
		"credentials", "creds",
		"scope", "scopes",
		"aliases",
		"alias",
		"q!",
	}
}

func builtinCommandByAlias(alias string) (string, bool) {
	switch alias {
	case "credentials", "creds":
		return "credentials", true
	case "scope", "scopes":
		return "scope", true
	case "aliases":
		return "aliases", true
	case "alias":
		return "alias", true
	case "q!":
		return "q!", true
	default:
		return "", false
	}
}

// bindingFor returns a pointer to the keyMap field an action name rebinds, or
// (nil,false) for a name outside rebindableActions. It is the single mapping from
// the config action-name vocabulary to keyMap fields; its cases must stay in step
// with rebindableActions (TestRebindableActionsMatchBindingFor guards that).
func (k *keyMap) bindingFor(action string) (*key.Binding, bool) {
	switch action {
	case "filter":
		return &k.Filter, true
	case "refresh":
		return &k.Refresh, true
	case "columns":
		return &k.Columns, true
	case "errors":
		return &k.Errors, true
	case "prefetch":
		return &k.Prefetch, true
	case "create":
		return &k.Create, true
	case "edit":
		return &k.Edit, true
	case "delete":
		return &k.Delete, true
	case "save":
		return &k.Save, true
	case "help":
		return &k.Help, true
	}
	return nil, false
}

// withOverrides returns a copy of the keyMap with bindings replaced for any
// known action name present in overrides with a non-empty key list. The mapping
// from action-name string to keyMap field is the stable contract config writers
// target (see config.Config.Keybindings); unknown action names and empty key
// lists are ignored so a stale or partial config can only widen, never break,
// the defaults.
//
// Each rebound binding preserves the existing help DESCRIPTION text (key.Help().
// Desc) so the footer help still reads correctly — only the bound keys and the
// help key-hint (set to the first new key) change. This deliberately does not
// touch the textEntryFocused() gating in handleGlobalKeys: printable single-char
// rebinds remain suppressed while a text input or list filter is focused, exactly
// as the built-in defaults are, so a custom binding can't fire mid-typing.
func (k keyMap) withOverrides(overrides map[string][]string) keyMap {
	if len(overrides) == 0 {
		return k
	}
	// bindingFor returns pointers into the receiver copy k so a match rebinds in
	// place. k is already a value copy, so mutating through these does not affect
	// the caller's keyMap.
	for action, keys := range overrides {
		field, ok := k.bindingFor(action)
		if !ok || len(keys) == 0 {
			continue
		}
		desc := field.Help().Desc
		// bubbletea v2 Key.String() returns the shifted character (shift+R -> "R",
		// not "shift+r"), so an uppercase rebind like {"R"} matches as written.
		*field = key.NewBinding(
			key.WithKeys(keys...),
			key.WithHelp(keys[0], desc),
		)
	}
	return k
}

// validateKeybindings returns human-readable warnings about a keybindings
// override map WITHOUT changing how it is applied: it is purely advisory, meant
// to be surfaced once at startup so a config typo — which withOverrides silently
// ignores by design (a stale config can only widen, never break, the defaults) —
// doesn't vanish without a trace. It flags unknown action names, empty key lists,
// and a key bound to more than one action within the override set. It does NOT
// flag collisions with up/down/enter/esc (owned by the bubbles components, not
// rebindable here) — only conflicts among the rebindable actions config writers
// actually control. Output order is stable so startup messages are deterministic.
func validateKeybindings(overrides map[string][]string) []string {
	if len(overrides) == 0 {
		return nil
	}
	known := make(map[string]bool, len(rebindableActions))
	for _, a := range rebindableActions {
		known[a] = true
	}
	actions := make([]string, 0, len(overrides))
	for a := range overrides {
		actions = append(actions, a)
	}
	sort.Strings(actions)

	var warnings []string
	keyOwner := map[string]string{} // key -> first rebindable action that bound it
	for _, action := range actions {
		keys := overrides[action]
		if !known[action] {
			warnings = append(warnings, fmt.Sprintf("keybindings: unknown action %q ignored; known actions: %s", action, strings.Join(rebindableActions, ", ")))
			continue
		}
		if len(keys) == 0 {
			warnings = append(warnings, fmt.Sprintf("keybindings: action %q has no keys; default binding kept", action))
			continue
		}
		for _, kk := range keys {
			if prev, dup := keyOwner[kk]; dup {
				warnings = append(warnings, fmt.Sprintf("keybindings: key %q bound to both %q and %q", kk, prev, action))
				continue
			}
			keyOwner[kk] = action
		}
	}
	return warnings
}

// ShortHelp implements help.KeyMap.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Select, k.Back, k.Filter, k.Help}
}

// FullHelp implements help.KeyMap.
func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Select, k.Back},
		{k.Filter, k.Refresh, k.Columns},
		{k.Errors, k.Prefetch, k.Save},
		{k.Create, k.Edit, k.Delete, k.Help},
	}
}

// Some screens respond to keys the global keyMap doesn't model, because they're
// handled inside bubbles components rather than by handleGlobalKeys. These
// bindings render context-sensitive help only.
var (
	listFilterHelpBinding = key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "filter"),
	)
	fieldSwitchHelpBinding = key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "switch"),
	)
	promptCompleteHelpBinding = key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "complete"),
	)
	rowMarkHelpBinding = key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "mark"),
	)
	resourceScrollHelpBinding = key.NewBinding(
		key.WithKeys("up", "down", "left", "right", "h", "j", "k", "l"),
		key.WithHelp("↑/↓/←/→ h/j/k/l", "scroll"),
	)
	resourceYAMLHelpBinding = key.NewBinding(
		key.WithKeys("y"),
		key.WithHelp("y", "YAML"),
	)
	rowMarkRangeHelpBinding = key.NewBinding(
		key.WithKeys("ctrl+space"),
		key.WithHelp("ctrl+space", "range"),
	)
	rowClearMarksHelpBinding = key.NewBinding(
		key.WithKeys("ctrl+\\"),
		key.WithHelp("ctrl+\\", "clear marks"),
	)
)

// bindingHelp adapts a flat, ordered []key.Binding into a help.KeyMap for the
// footer. ShortHelp renders the bindings in order on one line; FullHelp chunks
// them into columns of helpFullCols so the '?' full view mirrors the global
// keyMap's multi-column layout. Disabled bindings are skipped by the help bubble
// itself, so callers pass the full relevant set without filtering.
type bindingHelp []key.Binding

// helpFullCols is the number of bindings per column in the full ('?') help view,
// matching the global keyMap.FullHelp() grouping (rows of four).
const helpFullCols = 4

func (b bindingHelp) ShortHelp() []key.Binding { return b }

func (b bindingHelp) FullHelp() [][]key.Binding {
	var cols [][]key.Binding
	for i := 0; i < len(b); i += helpFullCols {
		end := i + helpFullCols
		if end > len(b) {
			end = len(b)
		}
		cols = append(cols, b[i:end])
	}
	return cols
}

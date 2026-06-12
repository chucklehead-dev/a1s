// Package keys owns the application key-binding vocabulary: the global key
// map, the config rebinding contract (action names -> bindings), the advisory
// startup validator, the context-sensitive help-only bindings, and the
// header/footer help layout type.
package keys

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
)

// Map holds the global key bindings. It implements help.KeyMap so the footer
// can render context-appropriate help.
type Map struct {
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
	Tag      key.Binding // 'T' bulk tag editor over marked/selected rows (list only)
	Save     key.Binding // 'ctrl+s' save/export current resource list
	Logs     key.Binding // 'l' event-stream logs pane (log-capable types only)
	History  key.Binding // 'H' CloudTrail history pane
	Metrics  key.Binding // 'M' CloudWatch metrics pane (catalogued types only)
	Session  key.Binding // '!' SSM instance session (AWS::EC2::Instance rows only)
	// Invoke opens the Lambda payload editor and invoke flow (AWS::Lambda::Function
	// rows only). 'i' is free in every browse context: the only other 'i' binding
	// is the "ignore" hotkey in the delete-error overlay, which is a different
	// overlay context that is never active during normal browser navigation.
	Invoke key.Binding // 'i' invoke Lambda function (AWS::Lambda::Function rows only)
	Help   key.Binding // '?' toggle full help
	Quit   key.Binding // retained for stale config validation; no default binding
	// Copy copies the selected row's identifier to the system clipboard via
	// OSC 52 (terminal-side, works over SSH). Capital Y is the sibling of
	// lowercase y (open YAML/detail view on the list).
	Copy key.Binding // 'Y' copy selected identifier

	// --- SQS (service wave) ---
	// Poll opens the SQS poll form for the selected AWS::SQS::Queue row. 'p'
	// is free on every other browse surface; peek/consume/produce/redrive are
	// the in-modal bindings in internal/app/svc/sqs (never reach handleGlobalKeys).
	Poll key.Binding // 'p' open SQS poll form (AWS::SQS::Queue rows only)
	// --- end SQS ---

	// Produce is the unified "add an item to this stream/queue/container" verb:
	// produce a Kinesis record, send an SQS message, publish an SNS topic,
	// start a Step Functions execution, author a new S3 object, or create a
	// DynamoDB item. Defaults to '+', deliberately sharing the key with Create:
	// the produce sites are all type-gated (streamable types, or inside a
	// service sub-surface), so on a streamable row/surface '+' means produce and
	// everywhere else it falls through to Create. Rebindable as "produce".
	Produce key.Binding // '+' produce/add an item (stream/queue/topic/container)
}

func Default() Map {
	return Map{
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
		Tag: key.NewBinding(
			key.WithKeys("T"),
			key.WithHelp("shift+t", "tags"),
		),
		Save: key.NewBinding(
			key.WithKeys("ctrl+s"),
			key.WithHelp("ctrl+s", "save"),
		),
		Logs: key.NewBinding(
			key.WithKeys("l"),
			key.WithHelp("l", "logs"),
		),
		History: key.NewBinding(
			key.WithKeys("H"),
			key.WithHelp("shift+h", "history"),
		),
		// 'M' (uppercase): the lowercase 'm'/space marks rows on the list, so
		// the metrics pane takes the shifted key — free on every browse surface.
		Metrics: key.NewBinding(
			key.WithKeys("M"),
			key.WithHelp("shift+m", "metrics"),
		),
		// '!' (shell-bang): chosen over 's' (the contexts table's sdk verb,
		// and too close to the save/sort vocabulary) and 'ctrl+t' (terminal
		// tab conventions). Free on every browse surface.
		Session: key.NewBinding(
			key.WithKeys("!"),
			key.WithHelp("!", "ssm session"),
		),
		Invoke: key.NewBinding(
			key.WithKeys("i"),
			key.WithHelp("i", "invoke"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
		// 'Y' (shift+y) is the keyboard sibling of 'y' (open YAML/detail):
		// free on every browse surface and distinct from tag 'T' (shift+t).
		Copy: key.NewBinding(
			key.WithKeys("Y"),
			key.WithHelp("shift+y", "copy id"),
		),
		// --- SQS ---
		Poll: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "poll queue"),
		),
		// --- end SQS ---
		// '+' shared with Create: produce is type-gated, so the two never
		// contend on the same row/surface (see the Produce field comment).
		Produce: key.NewBinding(
			key.WithKeys("+"),
			key.WithHelp("+", "produce"),
		),
	}
}

// RebindableActions is the action-name vocabulary config writers target (see
// config.Config.Keybindings). It is the single source of truth for both the
// override application (WithOverrides, via BindingFor) and the startup validator
// (Validate), so the two can't drift.
//
// Only actions whose dispatch actually consults the Map via key.Matches are
// listed: the global hotkeys handleGlobalKeys honors, plus refresh (matched in
// the list/detail screens). Deliberately omitted — up/down (owned by the bubbles
// list/table's own keymap) and select/back (enter/esc, dispatched as literals and
// entangled with the list's filter handling). Listing those would rebind only the
// help hint, not the behaviour — a misleading no-op — so they are not overridable.
var RebindableActions = []string{
	"filter", "refresh", "columns", "errors", "prefetch", "create", "edit", "delete", "tags", "save", "logs", "history", "metrics", "session", "copy", "invoke", "help",
	"poll",    // SQS poll form (AWS::SQS::Queue rows)
	"produce", // unified produce/add-item verb ('+'): Kinesis/SQS/SNS/SFN/S3/DynamoDB
}

// BindingFor returns a pointer to the Map field an action name rebinds, or
// (nil,false) for a name outside RebindableActions. It is the single mapping from
// the config action-name vocabulary to Map fields; its cases must stay in step
// with RebindableActions (TestRebindableActionsMatchBindingFor guards that).
func (k *Map) BindingFor(action string) (*key.Binding, bool) {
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
	case "tags":
		return &k.Tag, true
	case "save":
		return &k.Save, true
	case "logs":
		return &k.Logs, true
	case "history":
		return &k.History, true
	case "metrics":
		return &k.Metrics, true
	case "session":
		return &k.Session, true
	case "copy":
		return &k.Copy, true
	case "invoke":
		return &k.Invoke, true
	case "help":
		return &k.Help, true
	// --- SQS ---
	case "poll":
		return &k.Poll, true
		// --- end SQS ---
	case "produce":
		return &k.Produce, true
	}
	return nil, false
}

// WithOverrides returns a copy of the Map with bindings replaced for any
// known action name present in overrides with a non-empty key list. The mapping
// from action-name string to Map field is the stable contract config writers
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
func (k Map) WithOverrides(overrides map[string][]string) Map {
	if len(overrides) == 0 {
		return k
	}
	// BindingFor returns pointers into the receiver copy k so a match rebinds in
	// place. k is already a value copy, so mutating through these does not affect
	// the caller's Map.
	for action, keys := range overrides {
		field, ok := k.BindingFor(action)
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

// Validate returns human-readable warnings about a keybindings
// override map WITHOUT changing how it is applied: it is purely advisory, meant
// to be surfaced once at startup so a config typo — which WithOverrides silently
// ignores by design (a stale config can only widen, never break, the defaults) —
// doesn't vanish without a trace. It flags unknown action names, empty key lists,
// and a key bound to more than one action within the override set. It does NOT
// flag collisions with up/down/enter/esc (owned by the bubbles components, not
// rebindable here) — only conflicts among the rebindable actions config writers
// actually control. Output order is stable so startup messages are deterministic.
func Validate(overrides map[string][]string) []string {
	if len(overrides) == 0 {
		return nil
	}
	known := make(map[string]bool, len(RebindableActions))
	for _, a := range RebindableActions {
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
			warnings = append(warnings, fmt.Sprintf("keybindings: unknown action %q ignored; known actions: %s", action, strings.Join(RebindableActions, ", ")))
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
func (k Map) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Select, k.Back, k.Filter, k.Help}
}

// FullHelp implements help.KeyMap.
func (k Map) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Select, k.Back},
		{k.Filter, k.Refresh, k.Columns},
		{k.Errors, k.Prefetch, k.Save},
		{k.Logs, k.History, k.Tag, k.Session, k.Invoke},
		{k.Create, k.Edit, k.Delete, k.Copy, k.Help},
	}
}

// Some screens respond to keys the global Map doesn't model, because they're
// handled inside bubbles components rather than by handleGlobalKeys. These
// bindings render context-sensitive help only.
var (
	ListFilter = key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "filter"),
	)
	FieldSwitch = key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "switch"),
	)
	PromptComplete = key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "complete"),
	)
	RowMark = key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "mark"),
	)
	ResourceScroll = key.NewBinding(
		key.WithKeys("up", "down", "left", "right", "h", "j", "k", "l"),
		key.WithHelp("↑/↓/←/→ h/j/k/l", "scroll"),
	)
	RowSort = key.NewBinding(
		key.WithKeys("1", "2", "3", "4", "5", "6", "7", "8", "9", "0"),
		key.WithHelp("1-0", "sort"),
	)
	ResourceYAML = key.NewBinding(
		key.WithKeys("y"),
		key.WithHelp("y", "YAML"),
	)
	RelatedRefs = key.NewBinding(
		key.WithKeys("o"),
		key.WithHelp("o", "related"),
	)
	RelatedPeek = key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "peek"),
	)
	DetailSearch = key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "search"),
	)
	SearchNav = key.NewBinding(
		key.WithKeys("n", "N"),
		key.WithHelp("n/N", "next/prev"),
	)
	RowMarkRange = key.NewBinding(
		key.WithKeys("ctrl+space"),
		key.WithHelp("ctrl+space", "range"),
	)
	RowClearMarks = key.NewBinding(
		key.WithKeys("ctrl+\\"),
		key.WithHelp("ctrl+\\", "clear marks"),
	)
)

// BindingHelp adapts a flat, ordered []key.Binding into a help.KeyMap for the
// footer. ShortHelp renders the bindings in order on one line; FullHelp chunks
// them into columns of helpFullCols so the '?' full view mirrors the global
// Map's multi-column layout. Disabled bindings are skipped by the help bubble
// itself, so callers pass the full relevant set without filtering.
type BindingHelp []key.Binding

// helpFullCols is the number of bindings per column in the full ('?') help view,
// matching the global Map.FullHelp() grouping (rows of four).
const helpFullCols = 4

func (b BindingHelp) ShortHelp() []key.Binding { return b }

func (b BindingHelp) FullHelp() [][]key.Binding {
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

// HelpLayout splits a surface's live help into header actions and footer
// navigation (see helpLayoutController in cmd/a1s).
type HelpLayout struct {
	Header []key.Binding
	Footer []key.Binding
}

// HelpRow is one documented binding line: key hint, description, and an
// optional dimmed constraint note (e.g. "in the shard table"). It is the
// shared type service packages return from SurfaceHelpRows so the fullscreen
// help screen can single-source in-surface key documentation without importing
// cmd/a1s's private helpRow.
type HelpRow struct {
	Key  string
	Desc string
	Note string
}

// BindingHelpRow builds a HelpRow from a key.Binding's Help() text plus an
// optional note.
func BindingHelpRow(b key.Binding, note ...string) HelpRow {
	h := b.Help()
	r := HelpRow{Key: h.Key, Desc: h.Desc}
	if len(note) > 0 {
		r.Note = note[0]
	}
	return r
}

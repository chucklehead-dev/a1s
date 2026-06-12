package main

import (
	"reflect"
	"testing"
)

// TestBuiltinCommandTableConsistency guards the single-vocabulary contract:
// every derived view of builtinCommands (reserved namespace, alias resolution,
// palette rows) must agree with the table, and the reserved spellings must stay
// exactly the set config.ScopeIndex has always been given (resource-type
// aliases must not shadow them).
func TestBuiltinCommandTableConsistency(t *testing.T) {
	wantReserved := []string{"credentials", "creds", "scope", "scopes", "aliases", "types", "changes", "alarms", "alias", "theme", "skin", "accent", "metrics", "q!"}
	if got := builtinCommandAliases(); !reflect.DeepEqual(got, wantReserved) {
		t.Fatalf("builtinCommandAliases() = %v, want %v", got, wantReserved)
	}

	seen := map[string]string{}
	for _, c := range builtinCommands {
		if c.run == nil {
			t.Errorf("command %q has no run handler (palette selection would no-op)", c.name)
		}
		for _, spelling := range append([]string{c.name}, c.aliases...) {
			if prev, dup := seen[spelling]; dup {
				t.Errorf("spelling %q claimed by both %q and %q", spelling, prev, c.name)
			}
			seen[spelling] = c.name
			cmd, ok := builtinCommandByAlias(spelling)
			if !ok || cmd.name != c.name {
				t.Errorf("builtinCommandByAlias(%q) = (%q, %v), want %q", spelling, cmd.name, ok, c.name)
			}
		}
	}
	if _, ok := builtinCommandByAlias("not-a-command"); ok {
		t.Error("builtinCommandByAlias resolved an unknown spelling")
	}

	items := commandPaletteItems(nil)
	if len(items) != len(builtinCommands) {
		t.Fatalf("palette has %d command rows, want %d", len(items), len(builtinCommands))
	}
	for i, c := range builtinCommands {
		row, ok := items[i].(commandPaletteItem)
		if !ok || row.command != c.name || row.title != c.name || !reflect.DeepEqual(row.aliases, c.aliases) {
			t.Errorf("palette row %d = %#v, want command %q aliases %v", i, items[i], c.name, c.aliases)
		}
	}
}

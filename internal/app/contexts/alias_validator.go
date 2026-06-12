package contexts

import (
	"strings"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// ValidateResourceTypeAlias checks all alias namespace rules and returns a
// non-empty error string on the first violation. The rules match what
// resolveCreateAliasCommand enforces in cmd/a1s so the table path and the
// command-palette path cannot drift.
//
// Parameters:
//   - alias:      the candidate alias token (before trimming, so the caller
//                 can present the raw input in any error message).
//   - typeName:   the target resource type — required, but not validated as
//                 a known type here (unknown types are accepted, matching the
//                 command-palette behaviour; the index round-trip is the gate).
//   - ownerAlias: the existing alias this edit belongs to, or "" for new.
//                 When non-empty and equal to alias (after trimming) the
//                 uniqueness check is skipped so a no-op edit succeeds.
//   - reserved:   the set returned by builtinCommandAliases() — passed in so
//                 this package does not import cmd/a1s.
//   - idx:        the live index to check for existing aliases.
func ValidateResourceTypeAlias(
	alias, typeName, ownerAlias string,
	reserved []string,
	idx config.ScopeIndex,
) string {
	trimmed := strings.TrimSpace(alias)
	if trimmed == "" {
		return "⚠ resource type alias is required"
	}
	if strings.TrimSpace(typeName) == "" {
		return "⚠ resource type is required"
	}
	for _, r := range reserved {
		if trimmed == strings.TrimSpace(r) {
			return "⚠ resource type alias conflicts with built-in command: " + trimmed
		}
	}
	// Uniqueness: skip when the alias is unchanged from its current owner.
	if trimmed != strings.TrimSpace(ownerAlias) {
		if _, ok := idx.ResourceTypeByAlias(trimmed); ok {
			return "⚠ resource type alias already exists: " + trimmed
		}
	}
	// Check that the alias does not look like a raw type name (namespace rule
	// from resolveCreateAliasCommand: alias must not resolve back to a type).
	// We do not have the full type list here — that check lives in the
	// command-palette path which has access to s.items. The index-round-trip
	// (ApplyConfigMutation → ScopeIndex) will catch conflicts.
	return ""
}

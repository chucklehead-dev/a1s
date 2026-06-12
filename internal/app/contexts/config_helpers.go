package contexts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/config"
)

func NewGroupScopeID(alias string, cfg config.Config) config.GroupScopeID {
	base := mutate.ExportSlug(alias)
	if base == "resources" {
		base = "group"
	}
	used := make(map[config.GroupScopeID]struct{}, len(cfg.GroupScopes))
	for _, group := range cfg.GroupScopes {
		used[group.ID] = struct{}{}
	}
	candidate := config.GroupScopeID(base)
	if _, ok := used[candidate]; !ok {
		return candidate
	}
	for i := 2; ; i++ {
		candidate = config.GroupScopeID(fmt.Sprintf("%s-%d", base, i))
		if _, ok := used[candidate]; !ok {
			return candidate
		}
	}
}

func CredentialAliasExists(cfg config.Config, alias string) bool {
	alias = strings.TrimSpace(alias)
	for _, credential := range cfg.Credentials {
		if alias == strings.TrimSpace(firstNonEmpty(credential.Alias, string(credential.ID))) {
			return true
		}
	}
	return false
}

func CredentialAliasConflict(cfg config.Config, alias string, owner config.CredentialID) string {
	alias = strings.TrimSpace(alias)
	for _, credential := range cfg.Credentials {
		if credential.ID == owner {
			continue
		}
		if alias == strings.TrimSpace(firstNonEmpty(credential.Alias, string(credential.ID))) {
			return alias
		}
	}
	return ""
}

func UsedCredentialAliases(cfg config.Config) map[string]struct{} {
	used := make(map[string]struct{}, len(cfg.Credentials)*2)
	for _, credential := range cfg.Credentials {
		if alias := strings.TrimSpace(credential.Alias); alias != "" {
			used[alias] = struct{}{}
		}
		if credential.ID != "" {
			used[string(credential.ID)] = struct{}{}
		}
	}
	return used
}

func DefaultSSORoleCredentialAlias(item AccountRoleItem) string {
	account := firstNonEmpty(item.AccountName, item.AccountID)
	base := mutate.ExportSlug(account + "-" + item.RoleName)
	if base == "resources" {
		return "credential"
	}
	return base
}

// DefaultSDKProfileCredentialAlias is the picker's default alias for a
// discovered profile: the profile name, slugged like every generated alias.
func DefaultSDKProfileCredentialAlias(profile string) string {
	base := mutate.ExportSlug(profile)
	if base == "resources" {
		return "credential"
	}
	return base
}

func UniqueCredentialAlias(base string, used map[string]struct{}) string {
	if strings.TrimSpace(base) == "" {
		base = "credential"
	}
	if _, ok := used[base]; !ok {
		used[base] = struct{}{}
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, ok := used[candidate]; !ok {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

func ExistingSSORoleCredentialAlias(cfg config.Config, registrationID config.CredentialID, accountID, roleName string) (string, bool) {
	for _, credential := range cfg.Credentials {
		if credential.Provider != config.CredentialProviderSSORole || credential.SSORole == nil {
			continue
		}
		if credential.SSORole.RegistrationCredentialID == registrationID &&
			credential.SSORole.AccountID == accountID &&
			credential.SSORole.RoleName == roleName {
			return firstNonEmpty(credential.Alias, string(credential.ID)), true
		}
	}
	return "", false
}

// ExistingSDKProfileCredentialAlias reports the alias of an existing SDK
// credential bound to the given shared-config profile, if any (the picker's
// "exists" detection).
func ExistingSDKProfileCredentialAlias(cfg config.Config, profile string) (string, bool) {
	for _, credential := range cfg.Credentials {
		if credential.Provider != config.CredentialProviderSDKProfile || credential.SDKProfile == nil {
			continue
		}
		if strings.TrimSpace(credential.SDKProfile.Profile) == strings.TrimSpace(profile) {
			return firstNonEmpty(credential.Alias, string(credential.ID)), true
		}
	}
	return "", false
}

func NewCredentialID(alias string, cfg config.Config) config.CredentialID {
	base := mutate.ExportSlug(alias)
	if base == "resources" {
		base = "credential"
	}
	used := make(map[config.CredentialID]struct{}, len(cfg.Credentials))
	for _, credential := range cfg.Credentials {
		used[credential.ID] = struct{}{}
	}
	candidate := config.CredentialID(base)
	if _, ok := used[candidate]; !ok {
		return candidate
	}
	for i := 2; ; i++ {
		candidate = config.CredentialID(fmt.Sprintf("%s-%d", base, i))
		if _, ok := used[candidate]; !ok {
			return candidate
		}
	}
}

func TargetAliasFromConfig(cfg config.Config, ref config.ScopeRef) string {
	switch ref.Kind {
	case config.ScopeKindRegion:
		for _, rc := range cfg.RegionScopes {
			if string(rc.ID) == ref.ID {
				return firstNonEmpty(rc.Alias, string(rc.ID))
			}
		}
	case config.ScopeKindGroup:
		for _, group := range cfg.GroupScopes {
			if string(group.ID) == ref.ID {
				return firstNonEmpty(group.Alias, string(group.ID))
			}
		}
	}
	return ref.ID
}

func TargetAliasConflict(cfg config.Config, alias string, owner config.ScopeRef) string {
	alias = strings.TrimSpace(alias)
	for _, rc := range cfg.RegionScopes {
		ref := config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(rc.ID)}
		if ref == owner {
			continue
		}
		if alias == strings.TrimSpace(firstNonEmpty(rc.Alias, string(rc.ID))) {
			return alias
		}
	}
	for _, group := range cfg.GroupScopes {
		ref := config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(group.ID)}
		if ref == owner {
			continue
		}
		if alias == strings.TrimSpace(firstNonEmpty(group.Alias, string(group.ID))) {
			return alias
		}
	}
	return ""
}

func RenameTargetAlias(cfg *config.Config, ref config.ScopeRef, alias string) {
	ownerKind := config.AliasOwnerRegionScope
	switch ref.Kind {
	case config.ScopeKindRegion:
		for i := range cfg.RegionScopes {
			if string(cfg.RegionScopes[i].ID) == ref.ID {
				cfg.RegionScopes[i].Alias = alias
				break
			}
		}
	case config.ScopeKindGroup:
		ownerKind = config.AliasOwnerGroupScope
		for i := range cfg.GroupScopes {
			if string(cfg.GroupScopes[i].ID) == ref.ID {
				cfg.GroupScopes[i].Alias = alias
				break
			}
		}
	}
	for i := range cfg.ScopeAliasReservations {
		if cfg.ScopeAliasReservations[i].OwnerKind == ownerKind && cfg.ScopeAliasReservations[i].OwnerID == ref.ID {
			cfg.ScopeAliasReservations[i].Alias = alias
			return
		}
	}
	cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
		Alias:     alias,
		OwnerKind: ownerKind,
		OwnerID:   ref.ID,
	})
}

func ResolveCredentialToken(cfg config.Config, token string) (config.CredentialID, string, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", "", false
	}
	for _, credential := range cfg.Credentials {
		alias := firstNonEmpty(credential.Alias, string(credential.ID))
		if token == string(credential.ID) || token == strings.TrimSpace(credential.Alias) {
			return credential.ID, alias, true
		}
	}
	return "", "", false
}

func SSORegistrationFingerprint(id config.CredentialID, reg config.SSORegistrationCredentialProvider) string {
	return fingerprintParts(
		"sso-registration",
		string(id),
		strings.TrimSpace(reg.StartURL),
		strings.TrimSpace(reg.Region),
	)
}

func CredentialContextFingerprint(cfg config.Config, id config.CredentialID) string {
	return credentialContextFingerprintWithSeen(cfg, id, map[config.CredentialID]bool{})
}

func credentialContextFingerprintWithSeen(cfg config.Config, id config.CredentialID, seen map[config.CredentialID]bool) string {
	if seen[id] {
		return fingerprintParts("credential-cycle", string(id))
	}
	seen[id] = true
	defer delete(seen, id)
	for _, credential := range cfg.Credentials {
		if credential.ID != id {
			continue
		}
		parts := []string{
			"credential",
			string(credential.ID),
			string(credential.Provider),
			strings.TrimSpace(credential.Alias),
		}
		switch credential.Provider {
		case config.CredentialProviderSDKProfile:
			profile := ""
			if credential.SDKProfile != nil {
				profile = credential.SDKProfile.Profile
			}
			parts = append(parts, "sdk", strings.TrimSpace(profile))
		case config.CredentialProviderSSORegistration:
			if credential.SSORegistration != nil {
				parts = append(parts,
					"sso-registration",
					credential.SSORegistration.StartURL,
					credential.SSORegistration.Region,
				)
			}
		case config.CredentialProviderSSORole:
			if credential.SSORole != nil {
				registrationFingerprint := credentialContextFingerprintWithSeen(cfg, credential.SSORole.RegistrationCredentialID, seen)
				parts = append(parts,
					"sso-role",
					string(credential.SSORole.RegistrationCredentialID),
					registrationFingerprint,
					credential.SSORole.AccountID,
					credential.SSORole.AccountName,
					credential.SSORole.RoleName,
				)
			}
		case config.CredentialProviderAssumeRole:
			if credential.AssumeRole != nil {
				sourceFingerprint := credentialContextFingerprintWithSeen(cfg, credential.AssumeRole.SourceCredentialID, seen)
				parts = append(parts,
					"assume-role",
					string(credential.AssumeRole.SourceCredentialID),
					sourceFingerprint,
					credential.AssumeRole.RoleARN,
					credential.AssumeRole.SessionName,
					credential.AssumeRole.ExternalID,
					credential.AssumeRole.Policy,
					credential.AssumeRole.SourceIdentity,
				)
			}
		}
		return fingerprintParts(parts...)
	}
	return fingerprintParts("credential-missing", string(id))
}

func fingerprintParts(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func ParseOptionalInt32(raw string) (int32, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || value <= 0 {
		return 0, false
	}
	return int32(value), true
}

func ParseCredentialTags(raw string) ([]config.CredentialTag, bool) {
	parts := SplitCSV(raw)
	if len(parts) == 0 {
		return nil, true
	}
	out := make([]config.CredentialTag, 0, len(parts))
	for _, part := range parts {
		key, value, ok := strings.Cut(part, "=")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !ok || key == "" || value == "" {
			return nil, false
		}
		out = append(out, config.CredentialTag{Key: key, Value: value})
	}
	return out, true
}

func SplitCSV(raw string) []string {
	fields := strings.Split(raw, ",")
	out := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		if _, ok := seen[field]; ok {
			continue
		}
		seen[field] = struct{}{}
		out = append(out, field)
	}
	return out
}

func DefaultRegionScopeAliases(credentialAlias string, regions []string) []string {
	base := mutate.ExportSlug(credentialAlias)
	if base == "resources" {
		base = "resource"
	}
	out := make([]string, 0, len(regions))
	for _, region := range regions {
		out = append(out, base+"-"+mutate.ExportSlug(region))
	}
	return out
}

func DefaultGroupAlias(credentialAlias string, regions []string, idx config.ScopeIndex) string {
	base := mutate.ExportSlug(credentialAlias)
	if base == "resources" {
		base = "group"
	}
	candidate := base + "-group"
	if _, ok := idx.ScopeByAlias(candidate); !ok {
		return candidate
	}
	for i := 2; ; i++ {
		candidate = fmt.Sprintf("%s-group-%d", base, i)
		if _, ok := idx.ScopeByAlias(candidate); !ok {
			return candidate
		}
	}
}

func FirstTargetAliasConflict(idx config.ScopeIndex, aliases []string) string {
	seen := make(map[string]struct{}, len(aliases))
	for _, alias := range aliases {
		alias = strings.TrimSpace(alias)
		if alias == "" {
			return alias
		}
		if _, ok := idx.ScopeByAlias(alias); ok {
			return alias
		}
		if _, ok := seen[alias]; ok {
			return alias
		}
		seen[alias] = struct{}{}
	}
	return ""
}

func ContainsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func NewRegionScopeID(alias string, cfg config.Config) config.RegionScopeID {
	base := mutate.ExportSlug(alias)
	if base == "resources" {
		base = "resource"
	}
	used := make(map[config.RegionScopeID]struct{}, len(cfg.RegionScopes))
	for _, resource := range cfg.RegionScopes {
		used[resource.ID] = struct{}{}
	}
	candidate := config.RegionScopeID(base)
	if _, ok := used[candidate]; !ok {
		return candidate
	}
	for i := 2; ; i++ {
		candidate = config.RegionScopeID(fmt.Sprintf("%s-%d", base, i))
		if _, ok := used[candidate]; !ok {
			return candidate
		}
	}
}

func NonEmpty(values []string) []string {
	out := values[:0]
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

package awsclient

// SDK shared-config profile discovery. aws-sdk-go-v2 has no ListProfiles API
// (that helper exists only in the JS SDK), so discovery scans the section
// headers of the shared config file ([default], [profile NAME] — excluding
// [sso-session NAME] and [services NAME]) and the shared credentials file
// ([NAME]) directly, then enriches each discovered name best-effort through
// the public config.LoadSharedConfigProfile. Discovery never hard-fails: a
// missing or unreadable file contributes no names, and a profile that fails
// to load still appears with blank enrichment.

import (
	"bufio"
	"context"
	"os"
	"strings"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
)

// SDKProfile is one discovered shared-config profile.
type SDKProfile struct {
	Name string
	// Kind classifies how the profile resolves credentials (sso, assume-role,
	// web-identity, process, static); empty when the profile failed to load
	// or declares no recognizable credential source.
	Kind string
	// Region is the profile's configured region, when one is set.
	Region string
}

// SharedConfigFilePaths resolves the shared config and credentials file
// paths: AWS_CONFIG_FILE / AWS_SHARED_CREDENTIALS_FILE override the SDK's
// platform defaults. The SDK's Default*Filename helpers deliberately do NOT
// read those env vars, so the override happens here. getenv is injected so
// tests avoid the process environment.
func SharedConfigFilePaths(getenv func(string) string) (configFile, credentialsFile string) {
	configFile = strings.TrimSpace(getenv("AWS_CONFIG_FILE"))
	if configFile == "" {
		configFile = awsconfig.DefaultSharedConfigFilename()
	}
	credentialsFile = strings.TrimSpace(getenv("AWS_SHARED_CREDENTIALS_FILE"))
	if credentialsFile == "" {
		credentialsFile = awsconfig.DefaultSharedCredentialsFilename()
	}
	return configFile, credentialsFile
}

// DiscoverSDKProfiles lists the profiles declared in the given shared config
// and credentials files, config-file order first, then credentials-only
// profiles in credentials-file order, deduplicated to the first appearance.
// File paths are explicit (no $HOME or env reads) — resolve them through
// SharedConfigFilePaths.
func DiscoverSDKProfiles(ctx context.Context, configFile, credentialsFile string) []SDKProfile {
	names := mergeProfileNames(
		profileNamesFromFile(configFile, configSectionProfile),
		profileNamesFromFile(credentialsFile, credentialsSectionProfile),
	)
	if len(names) == 0 {
		return nil
	}
	out := make([]SDKProfile, 0, len(names))
	for _, name := range names {
		out = append(out, enrichSDKProfile(ctx, name, configFile, credentialsFile))
	}
	return out
}

// enrichSDKProfile loads one profile through the SDK's shared-config loader
// to derive its kind and region. Load failures leave the enrichment blank —
// the profile still shows up in the picker.
func enrichSDKProfile(ctx context.Context, name, configFile, credentialsFile string) SDKProfile {
	p := SDKProfile{Name: name}
	shared, err := awsconfig.LoadSharedConfigProfile(ctx, name, func(o *awsconfig.LoadSharedConfigOptions) {
		// Non-nil empty slices matter: a nil slice makes the SDK fall back to
		// its $HOME defaults, which would leak the real environment into tests.
		o.ConfigFiles = iniFileList(configFile)
		o.CredentialsFiles = iniFileList(credentialsFile)
	})
	if err != nil {
		return p
	}
	p.Kind = sharedConfigKind(shared)
	p.Region = shared.Region
	return p
}

// sharedConfigKind maps a loaded profile to a coarse credential-source label.
// Order matters for chained profiles: a web-identity profile also carries a
// role ARN, and an assume-role profile may chain off an SSO source.
func sharedConfigKind(sc awsconfig.SharedConfig) string {
	switch {
	case sc.WebIdentityTokenFile != "":
		return "web-identity"
	case sc.RoleARN != "":
		return "assume-role"
	case sc.SSOSession != nil || sc.SSOSessionName != "" || sc.SSOStartURL != "" || sc.SSOAccountID != "":
		return "sso"
	case sc.CredentialProcess != "":
		return "process"
	case sc.Credentials.HasKeys():
		return "static"
	default:
		return ""
	}
}

// iniFileList wraps one path for LoadSharedConfigOptions; an empty path
// yields an empty (non-nil) slice so the SDK does not substitute defaults.
func iniFileList(path string) []string {
	if strings.TrimSpace(path) == "" {
		return []string{}
	}
	return []string{path}
}

// mergeProfileNames keeps config-file order first, then appends
// credentials-only profiles in credentials-file order; duplicates collapse
// to their first appearance.
func mergeProfileNames(config, credentials []string) []string {
	seen := make(map[string]struct{}, len(config)+len(credentials))
	out := make([]string, 0, len(config)+len(credentials))
	for _, name := range append(config, credentials...) {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// profileNamesFromFile scans the section headers of one INI file, mapping
// each through parse. Missing or unreadable files yield no names.
func profileNamesFromFile(path string, parse func(string) (string, bool)) []string {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var names []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		section, ok := sectionHeader(scanner.Text())
		if !ok {
			continue
		}
		if name, ok := parse(section); ok {
			names = append(names, name)
		}
	}
	return names
}

// sectionHeader extracts the bracketed section name from one line; non-header
// lines (values, comments, blanks) report false.
func sectionHeader(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") {
		return "", false
	}
	end := strings.Index(line, "]")
	if end < 0 {
		return "", false
	}
	return strings.TrimSpace(line[1:end]), true
}

// configSectionProfile maps a config-file section to a profile name:
// [default] and [profile NAME] declare profiles; [sso-session NAME],
// [services NAME], and any other unprefixed section do not (mirroring the
// SDK's processConfigSections).
func configSectionProfile(section string) (string, bool) {
	if strings.EqualFold(section, "default") {
		return section, true
	}
	name, ok := strings.CutPrefix(section, "profile ")
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return "", false
	}
	return name, true
}

// credentialsSectionProfile maps a credentials-file section to a profile
// name: every non-empty section is a profile, named as written.
func credentialsSectionProfile(section string) (string, bool) {
	if section == "" {
		return "", false
	}
	return section, true
}

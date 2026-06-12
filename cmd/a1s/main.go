// a1s is a k9s-style terminal UI for browsing and mutating AWS resources
// through the CloudControl API.
//
// This package is the composition root: the root model and update dispatch,
// the screen/overlay registries and thin adapters, the shell frame, the
// command palette and resource-type picker, startup/resume routing, and
// awsSession with the client-resolution ladders. The browse, mutate, and
// contexts clusters live in internal/app behind small Host facades; do not
// carve further clusters out of this package. See docs/ARCHITECTURE.md.
package main

import (
	"fmt"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"io"
	"log"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/chucklehead-dev/a1s/internal/app/metrics"
	"github.com/chucklehead-dev/a1s/internal/config"
	appruntime "github.com/chucklehead-dev/a1s/internal/runtime"
)

// typeCacheTTL is how long a persisted CFN type description is served before
// re-fetching DescribeType. Type schemas/provisioning change rarely, so a generous
// TTL avoids repeat calls while still self-healing if a type definition changes.
// scopeCacheTTL is the freshness window for per-(account, region) resource-type
// lists. Public type lists change rarely and self-heal on cache miss.
const (
	typeCacheTTL  = 14 * 24 * time.Hour
	scopeCacheTTL = 14 * 24 * time.Hour
)

// debug enables the per-message debug log (see the A1S_DEBUG gate in rootCmd).
// It is a package-level flag rather than a model field so it stays out of the
// model's pure-state View() tests; Update() reads it as a write-only side
// channel. Tests never set it, so the dump is a no-op under test.
var debug bool

// These values are replaced by release builds. Local builds keep a useful,
// explicit development version instead of trying to infer git state at runtime.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

var readCredentialPassphrase = readTerminalPassphrase

func main() {
	if err := rootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func rootCmd() *cobra.Command {
	var (
		configDirFlag string
		cacheDirFlag  string
		resetConfig   bool
		readOnlyFlag  bool

		pageSizeFlag       int
		prefetchPagesFlag  int
		prefetchAheadFlag  int
		detailFetchersFlag int
		rateFlag           float64
	)

	cmd := &cobra.Command{
		Use:           "a1s",
		Short:         "A k9s-style TUI for the AWS CloudControl API",
		Version:       buildVersion(),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if resetConfig {
				result, err := resetConfigFromFlags(configDirFlag, cacheDirFlag)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "reset config directory %s and cache directory %s\n", result.configDir, result.cacheDir)
				return nil
			}

			dir, err := config.Dir(configDirFlag)
			if err != nil {
				return err
			}
			st, err := config.NewStore(dir)
			if err != nil {
				return err
			}

			// First-launch seeding (the feature-d / R4 posture): when no
			// config.yaml exists yet, write the materialized defaults —
			// including the built-in metrics catalog — to disk so the user can
			// see and edit what they actually run. Seed-only-on-create: an
			// existing config is authoritative and never overwritten here;
			// --reset-config is the re-sync path. LoadConfig below then reads
			// the freshly seeded file (or the user's existing one).
			if _, err := st.SeedDefaultsIfMissing(); err != nil {
				return err
			}

			cfg, err := st.LoadConfig()
			if err != nil {
				return err
			}
			creds, err := loadStartupCreds(cmd, st)
			if err != nil {
				return err
			}

			// Fetch-tuning flags override the persisted fetch: section. Each is
			// only applied when explicitly set, so an unset flag preserves the
			// config value (and then FetchConfig() fills any remaining zero).
			cfg.Fetch = resolveFetchOverrides(cfg.Fetch, fetchFlags{
				pageSize:       pageSizeFlag,
				prefetchPages:  prefetchPagesFlag,
				prefetchAhead:  prefetchAheadFlag,
				detailFetchers: detailFetchersFlag,
				rate:           rateFlag,
			}, cmd.Flags().Changed)

			// Persisted color-palette overrides need no startup hook: newModel
			// derives m.styles from the config (paletteForConfig: defaults ←
			// skin ← inline theme), so theme application rides the config
			// into model construction.

			// Advisory keybinding validation. withOverrides applies overrides
			// silently (a stale/partial config can only widen, never break, the
			// defaults), so a typo'd action or a conflicting key would otherwise
			// vanish without a trace. Surface those once here at load time — to
			// stderr, before the alt-screen takes over — without changing how the
			// overrides are applied.
			for _, w := range appkeys.Validate(cfg.Keybindings) {
				fmt.Fprintln(os.Stderr, w)
			}

			// Advisory metrics-section validation, same posture as the
			// keybindings warnings above: metrics.Resolve degrades a partial or
			// broken metrics: section chart-wise (drops the offending chart/view,
			// never the app), so a typo'd stat, token, or view name would
			// otherwise vanish silently. Surface those once here at load time, to
			// stderr, before the alt-screen takes over. The model re-resolves the
			// same (pure) catalog for the session; only the warnings are surfaced
			// here.
			if _, warnings := metrics.Resolve(config.DefaultMetrics(), cfg.Metrics); len(warnings) > 0 {
				for _, w := range warnings {
					fmt.Fprintln(os.Stderr, w)
				}
			}

			// A1S_DEBUG tees every tea.Msg to a debug log. The TUI owns the
			// terminal (AltScreen), so we can't log to stdout; tea.LogToFile points
			// log.Default() at a file you can `tail -f a1s-debug.log` in another
			// pane. Invaluable for the async paths (re-arming detail waiter, the gen
			// guard, stale-result drops). Off unless A1S_DEBUG is set.
			if os.Getenv("A1S_DEBUG") != "" {
				f, err := tea.LogToFile("a1s-debug.log", "a1s")
				if err != nil {
					return err
				}
				defer f.Close()
				debug = true
			}

			rt := appruntime.New(st, cfg, creds, appruntime.CacheOptions{
				DirOverride:    cacheDirFlag,
				TypeTTL:        typeCacheTTL,
				ScopeTTL:       scopeCacheTTL,
				FetchPanicHook: logFetchPanic,
				Warnf: func(format string, args ...any) {
					fmt.Fprintf(os.Stderr, format+"\n", args...)
				},
			})
			// Read-only mode: the flag wins over the persisted readOnly: key, but
			// only when explicitly set (so `--readonly=false` can override a
			// read-only config for one session). The resolved value rides the
			// Runtime, never cfg, so a flag-forced session can't persist it.
			rt.ReadOnly = resolveReadOnly(cfg.ReadOnly, readOnlyFlag, cmd.Flags().Changed)

			m := newModelWithRuntime(rt)
			if _, err := tea.NewProgram(m).Run(); err != nil {
				return err
			}
			// Under A1S_DEBUG, flush the fetcher's instrumentation counters on exit
			// (to a1s-debug.log, before the deferred Close) so a real session's
			// yield/throttle/stale-drop numbers are inspectable — the data the
			// "is the rate-limiter/yield loop earning its keep?" judgement needs.
			// m.fetch is a pointer shared with every Update copy, so the original
			// still reflects the accumulated counts.
			if debug && m.fetch != nil {
				log.Printf("a1s: fetch stats at exit: %+v", m.fetch.Stats())
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&configDirFlag, "config-dir", "", "config directory (default: the user config dir, e.g. ~/.config/a1s)")
	cmd.Flags().StringVar(&cacheDirFlag, "cache-dir", "", "cache directory for type/scope caches + prefetch state (default: the user cache dir, e.g. ~/.cache/a1s)")
	cmd.Flags().BoolVar(&resetConfig, "reset-config", false, "clear config, credentials, and cache files, write current defaults, then exit")
	cmd.Flags().BoolVar(&readOnlyFlag, "readonly", false, "disable resource create/edit/delete for this session (overrides the readOnly config key)")
	cmd.Flags().IntVar(&pageSizeFlag, "page-size", 0, "resources fetched per page (overrides config)")
	cmd.Flags().IntVar(&prefetchPagesFlag, "prefetch-pages", 0, "detail-prefetch window in pages around the cursor (overrides config)")
	cmd.Flags().IntVar(&prefetchAheadFlag, "prefetch-ahead", 0, "list rows to eagerly page in beyond the cursor (overrides config)")
	cmd.Flags().IntVar(&detailFetchersFlag, "detail-fetchers", 0, "concurrent GetResource detail workers (overrides config)")
	cmd.Flags().Float64Var(&rateFlag, "rate", 0, "max CloudControl requests per second (overrides config)")
	return cmd
}

func buildVersion() string {
	return fmt.Sprintf("%s (commit %s, built %s)", version, commit, date)
}

const startupPassphraseAttempts = 3

func loadStartupCreds(cmd *cobra.Command, st *config.Store) (config.Creds, error) {
	encrypted, err := st.Creds.Encrypted()
	if err != nil {
		return config.Creds{}, err
	}
	if !encrypted {
		return st.Creds.Load()
	}

	var lastErr error
	for attempt := 1; attempt <= startupPassphraseAttempts; attempt++ {
		passphrase, err := readCredentialPassphrase(cmd.ErrOrStderr(), "credentials passphrase: ")
		if err != nil {
			return config.Creds{}, fmt.Errorf("read credentials passphrase: %w", err)
		}
		if err := st.Creds.Unlock(passphrase); err != nil {
			lastErr = err
			fmt.Fprintln(cmd.ErrOrStderr(), "invalid credentials passphrase")
			continue
		}
		return st.Creds.Load()
	}
	return config.Creds{}, fmt.Errorf("unlock credentials after %d attempts: %w", startupPassphraseAttempts, lastErr)
}

func readTerminalPassphrase(prompt io.Writer, label string) (string, error) {
	if prompt != nil {
		fmt.Fprint(prompt, label)
		defer fmt.Fprintln(prompt)
	}
	passphrase, err := term.ReadPassword(os.Stdin.Fd())
	if err != nil {
		return "", err
	}
	return string(passphrase), nil
}

// resolveReadOnly layers the --readonly flag over the persisted readOnly:
// config key. Presence is keyed on `changed`, not the value, so an explicit
// `--readonly=false` overrides a read-only config for the session while an
// unset flag preserves the config value.
func resolveReadOnly(configValue, flagValue bool, changed func(string) bool) bool {
	if changed("readonly") {
		return flagValue
	}
	return configValue
}

// fetchFlags bundles the raw fetch-tuning flag values for resolveFetchOverrides.
type fetchFlags struct {
	pageSize       int
	prefetchPages  int
	prefetchAhead  int
	detailFetchers int
	rate           float64
}

// resolveFetchOverrides layers the fetch-tuning flags that were explicitly set
// on top of the persisted base settings, leaving unset flags untouched (so the
// config value — and then FetchConfig()'s zero-defaults — wins). changed reports
// whether a flag was set on the command line (cmd.Flags().Changed in production);
// pulling it behind a func makes the precedence table testable without building a
// cobra command. Presence is keyed on `changed`, NOT the value: zero is the
// deliberate "use default" sentinel for every knob, so a set 0 flag is
// indistinguishable from unset by value — and keying on changed is what keeps
// "unset == byte-identical defaults" (the golden suite's invariant) intact.
func resolveFetchOverrides(base config.FetchSettings, flags fetchFlags, changed func(string) bool) config.FetchSettings {
	if changed("page-size") {
		base.PageSize = flags.pageSize
	}
	if changed("prefetch-pages") {
		base.PrefetchPages = flags.prefetchPages
	}
	if changed("prefetch-ahead") {
		base.PrefetchAhead = flags.prefetchAhead
	}
	if changed("detail-fetchers") {
		base.DetailFetchers = flags.detailFetchers
	}
	if changed("rate") {
		base.RatePerSecond = flags.rate
	}
	return base
}

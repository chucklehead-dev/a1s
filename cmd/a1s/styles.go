package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// The palette and style-set TYPES live in internal/app/theme. The app reads
// styles from exactly one place: the theme.Styles value derived here from the
// config (defaults ← skin ← inline theme, plus the active scope's accent
// override) and wired into the model (m.styles) and the cluster Sessions.
// There are no package style globals.
type Styles = theme.Styles

// paletteForConfig resolves the layered base palette: built-in defaults ←
// the named skin (a user themes/ file, else a built-in) ← the inline theme:
// block. Pure given the filesystem; an empty config is identity onto
// theme.Default, and `skin: default` overlays values equal to the defaults,
// so both render byte-identically to the built-ins.
func paletteForConfig(themesDir string, cfg config.Config) theme.Palette {
	p := theme.Default
	if skin, ok := resolveSkin(themesDir, cfg.Skin); ok {
		p = skin.Overlay(p)
	}
	return overlayInlineTheme(p, cfg.Theme)
}

// paletteForTheme overlays non-empty config color overrides onto a copy of
// the default palette. Values outside the ValidColor vocabulary (ANSI
// indexes, hex, "default") are ignored field-wise.
func paletteForTheme(t config.Theme) theme.Palette {
	return overlayInlineTheme(theme.Default, t)
}

// overlayInlineTheme applies the inline theme: block — the final override
// layer — onto p.
func overlayInlineTheme(p theme.Palette, t config.Theme) theme.Palette {
	if c := theme.ValidColor(t.Accent); c != "" {
		p.Accent = c
	}
	if c := theme.ValidColor(t.Dim); c != "" {
		p.Dim = c
	}
	if c := theme.ValidColor(t.Err); c != "" {
		p.Err = c
	}
	if c := theme.ValidColor(t.Crumb); c != "" {
		p.Crumb = c
	}
	return p
}

// resolveSkin loads the named skin layer. A user file <themesDir>/<name>.yaml
// wins over a built-in of the same name (so a built-in can be customised by
// shadowing it); a present-but-malformed user file resolves to NO layer
// rather than silently falling through to the shadowed built-in. Empty,
// invalid, and unknown names also resolve to no layer — startup must never
// fail over a stale skin reference (widen, not break); the :theme command is
// the path that reports unknown names.
func resolveSkin(themesDir, name string) (theme.Skin, bool) {
	if !validSkinName(name) {
		return theme.Skin{}, false
	}
	if themesDir != "" {
		if data, err := os.ReadFile(filepath.Join(themesDir, name+".yaml")); err == nil {
			skin, err := theme.ParseSkin(data)
			return skin, err == nil
		}
	}
	return theme.BuiltinSkin(name)
}

// validSkinName accepts plain file-stem names (letters, digits, ".", "_",
// "-", not dot-led), keeping the themes/ lookup inside its directory.
func validSkinName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// availableSkinNames lists every selectable skin — the built-ins plus the
// *.yaml stems in themesDir — deduped and sorted, for the :theme command and
// its completions.
func availableSkinNames(themesDir string) []string {
	seen := make(map[string]struct{})
	var names []string
	add := func(n string) {
		if _, ok := seen[n]; ok {
			return
		}
		seen[n] = struct{}{}
		names = append(names, n)
	}
	for _, n := range theme.BuiltinSkinNames() {
		add(n)
	}
	if themesDir != "" {
		entries, err := os.ReadDir(themesDir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				n := strings.TrimSuffix(e.Name(), ".yaml")
				if n != e.Name() && validSkinName(n) {
					add(n)
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

// themesDirForStore resolves the user skin directory; a nil store (tests)
// has none.
func themesDirForStore(st *config.Store) string {
	if st == nil {
		return ""
	}
	return st.ThemesDir()
}

// applyStyles writes one Styles value into EVERY live copy: the model's, the
// help model's key/desc styles, and each cluster Session's (browse, contexts,
// streams, and sessions; mutate reads the browse Session through its embedded
// Host). This is the single styles-propagation path — construction, the
// :theme live switch, and per-scope accent changes all funnel through it, so
// a Session's value copy can never go stale relative to m.styles.
func (m *model) applyStyles(s Styles) {
	m.styles = s
	m.help.Styles.ShortKey = s.HotkeyLabel
	m.help.Styles.FullKey = s.HotkeyLabel
	m.help.Styles.ShortDesc = s.HotkeyDesc
	m.help.Styles.FullDesc = s.HotkeyDesc
	m.browse.Session.Styles = s
	m.contexts.Session.Styles = s
	m.streams.Session.Styles = s
	m.sessions.Session.Styles = s
	m.sfn.Session.Styles = s
}

// refreshStyles recomputes the live Styles value from the base palette plus
// the active scope's accent override and propagates it (applyStyles).
func (m *model) refreshStyles() {
	p := m.basePalette
	if m.scopeAccent != "" {
		p.Accent = m.scopeAccent
	}
	m.applyStyles(theme.FromPalette(p))
}

// switchSkin applies a named skin live (the :theme command): persist the
// choice, rebuild the base palette through the normal resolution order (so
// the inline theme: block keeps overriding, and the active scope accent
// keeps winning via refreshStyles), and re-propagate sizes since style
// changes can alter rendered widths. Returns false — changing nothing — when
// the name resolves to no skin.
func (m *model) switchSkin(name string) bool {
	themesDir := themesDirForStore(m.store)
	if _, ok := resolveSkin(themesDir, name); !ok {
		return false
	}
	m.cfg.Skin = name
	m.persistConfig()
	m.basePalette = paletteForConfig(themesDir, m.cfg)
	m.refreshStyles()
	m.propagateSize()
	return true
}

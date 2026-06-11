package theme

// Skin is the persisted color-document schema: a YAML file (or embedded
// built-in) whose fields mirror Palette one-to-one. Loading and layering
// policy live in cmd/a1s; this file owns the schema, parsing, the field-wise
// overlay, and the embedded built-ins.

import (
	"embed"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Skin is one named color document. Every field is optional: an empty or
// invalid field inherits the layer below (field-wise widen, not break).
// Field names mirror Palette; values use the ValidColor vocabulary.
type Skin struct {
	Accent        string `yaml:"accent,omitempty"`
	Dim           string `yaml:"dim,omitempty"`
	Err           string `yaml:"err,omitempty"`
	Crumb         string `yaml:"crumb,omitempty"`
	CrumbBg       string `yaml:"crumbBg,omitempty"`
	HeaderLabel   string `yaml:"headerLabel,omitempty"`
	HeaderValue   string `yaml:"headerValue,omitempty"`
	HotkeyLabel   string `yaml:"hotkeyLabel,omitempty"`
	HotkeyDesc    string `yaml:"hotkeyDesc,omitempty"`
	TitlePunct    string `yaml:"titlePunct,omitempty"`
	TitleScope    string `yaml:"titleScope,omitempty"`
	TitleCount    string `yaml:"titleCount,omitempty"`
	FilterFrame   string `yaml:"filterFrame,omitempty"`
	Logo          string `yaml:"logo,omitempty"`
	TableBorder   string `yaml:"tableBorder,omitempty"`
	PaletteBorder string `yaml:"paletteBorder,omitempty"`
	DiffAdd       string `yaml:"diffAdd,omitempty"`
	DiffDel       string `yaml:"diffDel,omitempty"`
	ProgressFill  string `yaml:"progressFill,omitempty"`
}

// ParseSkin decodes one skin document. Unknown keys are ignored (a newer
// skin file can only widen, not break, an older binary).
func ParseSkin(data []byte) (Skin, error) {
	var s Skin
	if err := yaml.Unmarshal(data, &s); err != nil {
		return Skin{}, fmt.Errorf("parse skin: %w", err)
	}
	return s, nil
}

// Overlay applies the skin's valid, non-empty colors onto a copy of p.
// Invalid values are ignored field-wise, matching the inline theme contract.
func (s Skin) Overlay(p Palette) Palette {
	overlay := func(dst *string, v string) {
		if c := ValidColor(v); c != "" {
			*dst = c
		}
	}
	overlay(&p.Accent, s.Accent)
	overlay(&p.Dim, s.Dim)
	overlay(&p.Err, s.Err)
	overlay(&p.Crumb, s.Crumb)
	overlay(&p.CrumbBg, s.CrumbBg)
	overlay(&p.HeaderLabel, s.HeaderLabel)
	overlay(&p.HeaderValue, s.HeaderValue)
	overlay(&p.HotkeyLabel, s.HotkeyLabel)
	overlay(&p.HotkeyDesc, s.HotkeyDesc)
	overlay(&p.TitlePunct, s.TitlePunct)
	overlay(&p.TitleScope, s.TitleScope)
	overlay(&p.TitleCount, s.TitleCount)
	overlay(&p.FilterFrame, s.FilterFrame)
	overlay(&p.Logo, s.Logo)
	overlay(&p.TableBorder, s.TableBorder)
	overlay(&p.PaletteBorder, s.PaletteBorder)
	overlay(&p.DiffAdd, s.DiffAdd)
	overlay(&p.DiffDel, s.DiffDel)
	overlay(&p.ProgressFill, s.ProgressFill)
	return p
}

// The built-in skins, embedded so they exist on every install with no files:
// "default" (exactly the Default palette), "catppuccin-latte" (light), and
// "catppuccin-mocha" (dark).
//
//go:embed skins/*.yaml
var builtinSkinFS embed.FS

const builtinSkinDir = "skins"

// BuiltinSkinNames returns the embedded skin names, sorted.
func BuiltinSkinNames() []string {
	entries, err := builtinSkinFS.ReadDir(builtinSkinDir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".yaml"))
	}
	sort.Strings(names)
	return names
}

// BuiltinSkin returns the named embedded skin.
func BuiltinSkin(name string) (Skin, bool) {
	data, err := builtinSkinFS.ReadFile(builtinSkinDir + "/" + name + ".yaml")
	if err != nil {
		return Skin{}, false
	}
	s, err := ParseSkin(data)
	if err != nil {
		return Skin{}, false
	}
	return s, true
}

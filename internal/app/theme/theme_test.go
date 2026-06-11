package theme

import (
	"reflect"
	"testing"
)

// TestValidColor exercises the color vocabulary table: ANSI16 indexes,
// ANSI256 indexes, hex (#rgb and #rrggbb), and the "default" keyword pass
// through; everything else — including non-canonical index spellings — is
// rejected to "" so an invalid config value is ignored field-wise.
func TestValidColor(t *testing.T) {
	for _, s := range []string{"0", "1", "8", "15", "16", "17", "123", "255", "#000000", "#cba6f7", "#CBA6F7", "#fff", "default"} {
		if got := ValidColor(s); got != s {
			t.Errorf("ValidColor(%q) = %q, want it accepted", s, got)
		}
	}
	for _, s := range []string{"", "01", " 1", "1 ", "-1", "256", "1000", "abc", "purple", "#", "#12", "#1234", "#12345", "#1234567", "#gggggg", "Default", "default "} {
		if got := ValidColor(s); got != "" {
			t.Errorf("ValidColor(%q) = %q, want rejected to \"\"", s, got)
		}
	}
}

// TestSkinOverlayFieldwise checks the overlay contract: valid fields
// override, empty fields inherit, and invalid fields are ignored — the same
// widen-not-break rule the inline theme block follows.
func TestSkinOverlayFieldwise(t *testing.T) {
	p := Skin{
		Accent:  "#cba6f7",
		Dim:     "240",
		Err:     "purple", // invalid: ignored, Default.Err survives
		CrumbBg: "default",
	}.Overlay(Default)

	if p.Accent != "#cba6f7" {
		t.Errorf("accent = %q, want hex override", p.Accent)
	}
	if p.Dim != "240" {
		t.Errorf("dim = %q, want ANSI256 override", p.Dim)
	}
	if p.Err != Default.Err {
		t.Errorf("err = %q, want invalid value ignored (default %q)", p.Err, Default.Err)
	}
	if p.CrumbBg != DefaultColor {
		t.Errorf("crumbBg = %q, want the default-color keyword", p.CrumbBg)
	}
	if p.Logo != Default.Logo || p.TableBorder != Default.TableBorder {
		t.Errorf("unset fields drifted: logo=%q tableBorder=%q", p.Logo, p.TableBorder)
	}

	// The zero skin is identity.
	if p := (Skin{}).Overlay(Default); p != Default {
		t.Errorf("zero skin should be identity, got %+v", p)
	}
}

// TestParseSkinIgnoresUnknownKeys proves a newer skin file cannot break an
// older binary: unknown keys parse cleanly and known keys still land.
func TestParseSkinIgnoresUnknownKeys(t *testing.T) {
	s, err := ParseSkin([]byte("accent: \"5\"\nfutureRole: \"#123456\"\n"))
	if err != nil {
		t.Fatalf("ParseSkin: %v", err)
	}
	if s.Accent != "5" {
		t.Errorf("accent = %q, want 5", s.Accent)
	}

	if _, err := ParseSkin([]byte(":\tnot yaml")); err == nil {
		t.Error("malformed YAML should return an error")
	}
}

// TestBuiltinSkins pins the embedded set and the two identity contracts: the
// expected three names exist, every built-in parses into a fully-valid
// overlay, and the "default" skin overlays to EXACTLY the Default palette —
// the byte-identity base for `skin: default`.
func TestBuiltinSkins(t *testing.T) {
	want := []string{"catppuccin-latte", "catppuccin-mocha", "default"}
	if got := BuiltinSkinNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("BuiltinSkinNames() = %v, want %v", got, want)
	}

	for _, name := range want {
		skin, ok := BuiltinSkin(name)
		if !ok {
			t.Fatalf("BuiltinSkin(%q) missing", name)
		}
		// Every field of a built-in must be present and valid: a built-in
		// never inherits, so the overlay is a total palette replacement.
		v := reflect.ValueOf(skin)
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i).Name
			value := v.Field(i).String()
			if value == "" {
				t.Errorf("builtin %q: field %s is empty", name, field)
			} else if ValidColor(value) == "" {
				t.Errorf("builtin %q: field %s = %q is not a valid color", name, field, value)
			}
		}
	}

	defaultSkin, _ := BuiltinSkin("default")
	if p := defaultSkin.Overlay(Default); p != Default {
		t.Errorf("the default skin must equal theme.Default exactly, got %+v", p)
	}

	if _, ok := BuiltinSkin("no-such-skin"); ok {
		t.Error("unknown builtin name should not resolve")
	}
}

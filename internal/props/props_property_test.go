package props

// Property-based tests (hegel) that complement the table-driven cases in
// props_test.go. Each test states an invariant that must hold across a wide
// range of generated inputs; the table tests pin down specific examples, these
// pin down the general shape. All assertions go through the exported API.

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"testing"
	"unicode"

	"gopkg.in/yaml.v3"

	"hegel.dev/go/hegel"
)

// Curated alphabets keep generated inputs bounded and fast while still covering
// the genuinely interesting cases. scalarAlpha deliberately includes the
// YAML-ambiguous tokens (letters that can spell true/false/null, digits, and
// indicator characters such as ':' '#' '-') so the JSON->YAML round-trip is
// stressed where it is most likely to leak.
const (
	alphaChars  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digitChars  = "0123456789"
	scalarAlpha = alphaChars + digitChars + ` :#-{}[],"'.`
	keyAlpha    = alphaChars + digitChars + "_-."
)

// drawScalar draws a single JSON scalar as a Go value: int, bool, string, or
// nil. Integers are kept well within float64's exact-integer range so the
// json (float64) <-> display round-trip is lossless.
func drawScalar(tc hegel.TestCase) any {
	switch hegel.Draw(tc, hegel.Integers(0, 3)) {
	case 0:
		return hegel.Draw(tc, hegel.Integers(-1_000_000, 1_000_000))
	case 1:
		return hegel.Draw(tc, hegel.Booleans())
	case 2:
		return hegel.Draw(tc, hegel.Text().MaxSize(8).Alphabet(scalarAlpha))
	default:
		return nil
	}
}

// jsonValueGen builds a generator of arbitrary JSON-shaped values: scalars at
// depth 0, and at deeper levels also arrays and string-keyed objects whose
// elements recurse one level shallower. Recursion is lazy (it only fires when a
// container branch is actually drawn), so the depth bound keeps values small.
func jsonValueGen(depth int) hegel.Generator[any] {
	return hegel.Composite(func(tc hegel.TestCase) any {
		if depth <= 0 {
			return drawScalar(tc)
		}
		switch hegel.Draw(tc, hegel.Integers(0, 5)) {
		case 4:
			return hegel.Draw(tc, hegel.Lists(jsonValueGen(depth-1)).MaxSize(3))
		case 5:
			return hegel.Draw(tc, hegel.Maps(
				hegel.Text().MinSize(1).MaxSize(5).Alphabet(keyAlpha),
				jsonValueGen(depth-1),
			).MaxSize(3))
		default:
			return drawScalar(tc)
		}
	})
}

// normalizeJSON re-encodes a value through JSON so that numbers settle into a
// single Go type. It exists because yaml.v3 decodes integers into int while
// encoding/json decodes them into float64; without this both decodings would
// represent the same data with different Go types and reflect.DeepEqual would
// spuriously fail.
func normalizeJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}

// permuteCase returns s with the case of each letter independently flipped at
// random, exercising the case-insensitive lookup.
func permuteCase(tc hegel.TestCase, s string) string {
	rs := []rune(s)
	for i, r := range rs {
		if hegel.Draw(tc, hegel.Booleans()) {
			rs[i] = unicode.ToUpper(r)
		} else {
			rs[i] = unicode.ToLower(r)
		}
	}
	return string(rs)
}

// Property 1: PropertiesToYAML is total (never panics on any text) and, when the
// input is not valid JSON, returns it byte-for-byte unchanged.
func TestPropertiesToYAMLTotalityAndFallback(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		s := hegel.Draw(ht, hegel.Text().MaxSize(24).Alphabet(scalarAlpha))
		out := PropertiesToYAML(s) // reaching here at all proves no panic
		var probe any
		if json.Unmarshal([]byte(s), &probe) != nil {
			// Not valid JSON => must be echoed back verbatim.
			if out != s {
				ht.Fatalf("non-JSON input not returned unchanged:\n  in =%q\n  out=%q", s, out)
			}
		}
	})
}

// Property 2: for any JSON value, PropertiesToYAML produces YAML that decodes to
// the same data as the original JSON (compared after normalizing numbers).
func TestPropertiesToYAMLRoundTrip(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		v := hegel.Draw(ht, jsonValueGen(3))
		raw, err := json.Marshal(v)
		if err != nil {
			ht.Fatalf("json.Marshal(%#v): %v", v, err)
		}
		out := PropertiesToYAML(string(raw))

		var fromYAML any
		if err := yaml.Unmarshal([]byte(out), &fromYAML); err != nil {
			ht.Fatalf("yaml.Unmarshal of PropertiesToYAML output failed: %v\nyaml:\n%s", err, out)
		}
		var fromJSON any
		if err := json.Unmarshal(raw, &fromJSON); err != nil {
			ht.Fatalf("json.Unmarshal(%s): %v", raw, err)
		}
		if !reflect.DeepEqual(normalizeJSON(fromYAML), normalizeJSON(fromJSON)) {
			ht.Fatalf("round-trip mismatch:\n  json=%s\n  yaml=%s\n  fromYAML=%#v\n  fromJSON=%#v",
				raw, out, fromYAML, fromJSON)
		}
	})
}

// Property 3: TopLevelKeys returns exactly the object's keys for a JSON object,
// and nil for input that does not decode as a JSON object.
func TestTopLevelKeysProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		// Object => set(result) == set(keys).
		obj := hegel.Draw(ht, hegel.Maps(
			hegel.Text().MinSize(1).MaxSize(8).Alphabet(keyAlpha),
			jsonValueGen(0),
		).MinSize(0).MaxSize(6))
		raw, err := json.Marshal(obj)
		if err != nil {
			ht.Fatalf("marshal object: %v", err)
		}
		got := TopLevelKeys(string(raw))
		want := make([]string, 0, len(obj))
		for k := range obj {
			want = append(want, k)
		}
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			ht.Fatalf("TopLevelKeys(%s) = %#v, want keys %#v", raw, got, want)
		}

		// A non-empty JSON array is not an object => nil.
		arr := hegel.Draw(ht, hegel.Lists(jsonValueGen(0)).MinSize(1).MaxSize(4))
		araw, err := json.Marshal(arr)
		if err != nil {
			ht.Fatalf("marshal array: %v", err)
		}
		if k := TopLevelKeys(string(araw)); k != nil {
			ht.Fatalf("TopLevelKeys(%s) = %#v, want nil for array", araw, k)
		}

		// Garbage that fails to decode into a JSON object => nil. The guard uses
		// the exact type TopLevelKeys decodes into, so we only assert when the
		// production code is genuinely on its error path.
		garbage := hegel.Draw(ht, hegel.Text().MaxSize(20).Alphabet(`{}[]":,`+alphaChars[:3]+digitChars[:3]+" "))
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(garbage), &m) != nil {
			if k := TopLevelKeys(garbage); k != nil {
				ht.Fatalf("TopLevelKeys(%q) = %#v, want nil for garbage", garbage, k)
			}
		}
	})
}

// Property 4: ParsePropsKeys looks up keys case-insensitively — querying any
// case permutation of the stored key returns the stored value's display string.
func TestParsePropsKeysCaseInsensitiveProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		key := hegel.Draw(ht, hegel.Text().MinSize(1).MaxSize(10).Alphabet(alphaChars))
		val := hegel.Draw(ht, hegel.Text().MinSize(1).MaxSize(10).Alphabet(alphaChars+digitChars))
		raw, err := json.Marshal(map[string]any{key: val})
		if err != nil {
			ht.Fatalf("marshal: %v", err)
		}
		perm := permuteCase(ht, key)
		got := ParsePropsKeys(ptr(string(raw)), []string{perm})
		if got[perm] != val {
			ht.Fatalf("case-insensitive lookup: stored key=%q queried=%q got=%q want=%q",
				key, perm, got[perm], val)
		}
	})
}

// Property 5: ParsePropsKeys finds a key buried under arbitrary nesting of
// objects and single-object arrays (depth 1-4). The outermost layer is always
// an object because ParsePropsKeys only decodes a top-level JSON object.
func TestParsePropsKeysRecursiveLookupProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		key := hegel.Draw(ht, hegel.Text().MinSize(1).MaxSize(8).Alphabet(alphaChars))
		val := hegel.Draw(ht, hegel.Text().MinSize(1).MaxSize(8).Alphabet(alphaChars+digitChars))
		depth := hegel.Draw(ht, hegel.Integers(1, 4))

		var node any = map[string]any{key: val}
		for i := 0; i < depth; i++ {
			// Wrapper keys carry an underscore+digit, so they can never EqualFold
			// the pure-letter target key: the target is found, not a wrapper.
			wrapKey := fmt.Sprintf("_%d", i)
			if hegel.Draw(ht, hegel.Booleans()) {
				node = map[string]any{wrapKey: node}
			} else {
				// Array-of-objects: lookupKey recurses into map elements of arrays.
				node = map[string]any{wrapKey: []any{node}}
			}
		}
		raw, err := json.Marshal(node)
		if err != nil {
			ht.Fatalf("marshal: %v", err)
		}
		got := ParsePropsKeys(ptr(string(raw)), []string{key})
		if got[key] != val {
			ht.Fatalf("recursive lookup depth=%d key=%q: got=%q want=%q\nraw=%s",
				depth, key, got[key], val, raw)
		}
	})
}

// Tag property: the two CloudFormation tag shapes are interchangeable —
// TagValues extracts the SAME map from the [{"Key":k,"Value":v}] list form
// and the {k: v} map form, for any drawn tag set. Keys are drawn distinct
// (the map form dedupes by construction; the list form must agree).
func TestTagValuesListAndMapFormsAgreeProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		tags := hegel.Draw(ht, hegel.Maps(
			hegel.Text().MinSize(1).MaxSize(8).Alphabet(keyAlpha),
			hegel.Text().MinSize(0).MaxSize(8).Alphabet(alphaChars+digitChars),
		).MinSize(1).MaxSize(6))

		list := make([]map[string]string, 0, len(tags))
		for k, v := range tags {
			list = append(list, map[string]string{"Key": k, "Value": v})
		}
		listRaw, err := json.Marshal(map[string]any{"Tags": list})
		if err != nil {
			ht.Fatalf("marshal list form: %v", err)
		}
		mapRaw, err := json.Marshal(map[string]any{"Tags": tags})
		if err != nil {
			ht.Fatalf("marshal map form: %v", err)
		}

		fromList := TagValues(string(listRaw))
		fromMap := TagValues(string(mapRaw))
		if !maps.Equal(fromList, fromMap) {
			ht.Fatalf("forms disagree:\n list: %#v\n map:  %#v\n tags: %#v", fromList, fromMap, tags)
		}
		if !maps.Equal(fromList, tags) {
			ht.Fatalf("extracted tags != input: got %#v want %#v", fromList, tags)
		}
	})
}

// Property 6: a key absent from the blob (under case-folding) yields the empty
// string and is not even present in the result map. Object keys are drawn from
// digits only while the query key is letters only, so they are disjoint under
// strings.EqualFold by construction.
func TestParsePropsKeysMissingKeyProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		key := hegel.Draw(ht, hegel.Text().MinSize(1).MaxSize(8).Alphabet(alphaChars))
		// Scalar values only, so no nested object can smuggle in a matching key.
		obj := hegel.Draw(ht, hegel.Maps(
			hegel.Text().MinSize(1).MaxSize(6).Alphabet(digitChars),
			jsonValueGen(0),
		).MinSize(0).MaxSize(6))
		raw, err := json.Marshal(obj)
		if err != nil {
			ht.Fatalf("marshal: %v", err)
		}
		got := ParsePropsKeys(ptr(string(raw)), []string{key})
		if got[key] != "" {
			ht.Fatalf("missing key %q should read as empty, got %q (obj=%s)", key, got[key], raw)
		}
		if _, present := got[key]; present {
			ht.Fatalf("missing key %q should be absent from result map (obj=%s)", key, raw)
		}
	})
}

// Property 7: integer values display via the public API with no trailing ".0"
// (matching strconv.Itoa), and fractional floats parse without panic and
// round-trip through the display string.
func TestParsePropsKeysScalarFormattingProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		// Integers: {"k": n} -> strconv.Itoa(n).
		n := hegel.Draw(ht, hegel.Integers(-1_000_000_000, 1_000_000_000))
		iraw, err := json.Marshal(map[string]any{"k": n})
		if err != nil {
			ht.Fatalf("marshal int: %v", err)
		}
		if got := ParsePropsKeys(ptr(string(iraw)), []string{"k"})["k"]; got != strconv.Itoa(n) {
			ht.Fatalf("int formatting: n=%d got=%q want=%q", n, got, strconv.Itoa(n))
		}

		// Floats: must not panic and the display string must parse back to f.
		f := hegel.Draw(ht, hegel.Floats[float64]().Min(-1e6).Max(1e6).AllowNaN(false).AllowInfinity(false))
		fraw, err := json.Marshal(map[string]any{"k": f})
		if err != nil {
			ht.Fatalf("marshal float: %v", err)
		}
		gotF := ParsePropsKeys(ptr(string(fraw)), []string{"k"})["k"]
		parsed, perr := strconv.ParseFloat(gotF, 64)
		if perr != nil {
			ht.Fatalf("float display %q not parseable: %v (f=%v)", gotF, perr, f)
		}
		if parsed != f {
			ht.Fatalf("float round-trip: f=%v display=%q parsed=%v", f, gotF, parsed)
		}
	})
}

// Property 8: ParseSchemaProperties returns the schema's property names sorted,
// and nil when there is no decodable "properties" object.
func TestParseSchemaPropertiesProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		propsMap := hegel.Draw(ht, hegel.Maps(
			hegel.Text().MinSize(1).MaxSize(10).Alphabet(alphaChars+digitChars),
			hegel.Integers(0, 3),
		).MinSize(1).MaxSize(8))
		schema, err := json.Marshal(map[string]any{"properties": propsMap})
		if err != nil {
			ht.Fatalf("marshal schema: %v", err)
		}
		got := ParseSchemaProperties(string(schema))
		if !slices.IsSorted(got) {
			ht.Fatalf("ParseSchemaProperties not sorted: %#v (schema=%s)", got, schema)
		}
		want := make([]string, 0, len(propsMap))
		for k := range propsMap {
			want = append(want, k)
		}
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			ht.Fatalf("ParseSchemaProperties = %#v, want %#v (schema=%s)", got, want, schema)
		}

		// A schema with no "properties" object => nil.
		noProps, err := json.Marshal(map[string]any{"typeName": "AWS::Foo::Bar"})
		if err != nil {
			ht.Fatalf("marshal no-props: %v", err)
		}
		if k := ParseSchemaProperties(string(noProps)); k != nil {
			ht.Fatalf("schema without properties should yield nil, got %#v", k)
		}

		// Garbage that is not valid JSON => nil.
		garbage := hegel.Draw(ht, hegel.Text().MaxSize(20).Alphabet(`{}[]":,`+alphaChars[:3]+digitChars[:3]+" "))
		var probe any
		if json.Unmarshal([]byte(garbage), &probe) != nil {
			if k := ParseSchemaProperties(garbage); k != nil {
				ht.Fatalf("garbage schema %q should yield nil, got %#v", garbage, k)
			}
		}
	})
}

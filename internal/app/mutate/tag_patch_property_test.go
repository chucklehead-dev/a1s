package mutate

// Hegel property for the bulk tag editor's patch construction, run against
// the SAME RFC 6902 applicator the testworld mock's UpdateResource uses
// (testworld.ApplyJSONPatch): for any generated Tags state in either
// CloudFormation shape (or absent) and any set/remove spec,
//
//   - the patch applies cleanly,
//   - application is SHAPE-PRESERVING (a list stays a list, a map stays a
//     map; absent becomes the canonical list only on set),
//   - the post-state satisfies the spec and leaves every other tag untouched,
//   - and rebuilding the patch against the post-state is empty — set/remove
//     are IDEMPOTENT, so re-running a batch never submits a second update.

import (
	"encoding/json"
	"fmt"
	"testing"

	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestTagPatchShapePreservingAndIdempotentProperty(t *testing.T) {
	keys := []string{"Name", "Env", "Team", "a/b", "~k", "cost center"}
	values := []string{"", "web", "dev", "prod", "x/y"}
	shapes := []string{"list", "map", "absent"}

	hegel.Test(t, func(ht *hegel.T) {
		// A small overlapping key domain so set/remove frequently collide
		// with existing tags. Keys are unique per resource (the AWS model).
		shape := hegel.Draw(ht, hegel.SampledFrom(shapes))
		current := map[string]string{}
		if shape != "absent" { // an absent member carries no tags at all
			for _, i := range hegel.Draw(ht, hegel.Lists(hegel.Integers(0, len(keys)-1)).MaxSize(len(keys))) {
				current[keys[i]] = hegel.Draw(ht, hegel.SampledFrom(values))
			}
		}
		doc := tagDocJSON(t, shape, current)

		spec := TagSpec{
			Remove: hegel.Draw(ht, hegel.Booleans()),
			Key:    hegel.Draw(ht, hegel.SampledFrom(keys)),
			Value:  hegel.Draw(ht, hegel.SampledFrom(values)),
		}

		patch, err := BuildTagPatch(doc, spec)
		if err != nil {
			ht.Fatalf("BuildTagPatch(%s, %+v): %v", doc, spec, err)
		}

		next := doc
		if patch == "" {
			// No-op only when the state already satisfies the spec.
			got, ok := current[spec.Key]
			if spec.Remove && ok {
				ht.Fatalf("empty remove patch but %q is present in %s", spec.Key, doc)
			}
			if !spec.Remove && (!ok || got != spec.Value) {
				ht.Fatalf("empty set patch but %q != %q in %s", spec.Key, spec.Value, doc)
			}
		} else {
			next, err = testworld.ApplyJSONPatch(doc, patch)
			if err != nil {
				ht.Fatalf("ApplyJSONPatch(%s, %s): %v", doc, patch, err)
			}
		}

		// Shape preservation: absent only ever becomes the canonical list,
		// and only on set.
		wantShape := shape
		if shape == "absent" && !spec.Remove {
			wantShape = "list"
		}
		if got := tagShapeOf(t, next); got != wantShape {
			ht.Fatalf("post-state shape = %s, want %s (patch %s over %s)", got, wantShape, patch, doc)
		}

		// The post-state satisfies the spec and preserves every other tag.
		want := map[string]string{}
		for k, v := range current {
			want[k] = v
		}
		if spec.Remove {
			delete(want, spec.Key)
		} else {
			want[spec.Key] = spec.Value
		}
		got := props.TagValues(next)
		if len(got) != len(want) {
			ht.Fatalf("post-state tags = %v, want %v (patch %s over %s)", got, want, patch, doc)
		}
		for k, v := range want {
			if got[k] != v {
				ht.Fatalf("post-state tag %q = %q, want %q (patch %s over %s)", k, got[k], v, patch, doc)
			}
		}

		// Idempotence: the spec is already satisfied, so rebuilding must be
		// a no-op.
		again, err := BuildTagPatch(next, spec)
		if err != nil {
			ht.Fatalf("BuildTagPatch(post-state): %v", err)
		}
		if again != "" {
			ht.Fatalf("rebuild against post-state = %s, want empty (post %s)", again, next)
		}
	})
}

// tagDocJSON renders a current-state document with tags in the given shape.
func tagDocJSON(t *testing.T, shape string, tags map[string]string) string {
	t.Helper()
	doc := map[string]any{"Id": "i-1"}
	switch shape {
	case "list":
		list := make([]any, 0, len(tags))
		for _, k := range sortedTagKeys(tags) {
			list = append(list, map[string]any{"Key": k, "Value": tags[k]})
		}
		doc["Tags"] = list
	case "map":
		m := map[string]any{}
		for k, v := range tags {
			m[k] = v
		}
		doc["Tags"] = m
	case "absent":
		// no member
	default:
		t.Fatalf("unknown shape %q", shape)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func sortedTagKeys(tags map[string]string) []string {
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ { // insertion sort: tiny domains
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// tagShapeOf classifies the post-state's top-level Tags member.
func tagShapeOf(t *testing.T, docJSON string) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		t.Fatalf("post-state is not JSON: %v", err)
	}
	tags, ok := doc["Tags"]
	if !ok || tags == nil {
		return "absent"
	}
	switch tags.(type) {
	case []any:
		return "list"
	case map[string]any:
		return "map"
	default:
		return fmt.Sprintf("%T", tags)
	}
}

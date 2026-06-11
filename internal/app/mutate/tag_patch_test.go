package mutate

// Table tests for BuildTagPatch: both CloudFormation Tags shapes, the
// absent-Tags create, the remove-last-tag case, idempotent no-ops, RFC 6901
// escaping, and the error paths. The patch documents are asserted literally —
// they are the wire contract UpdateResource submits.

import (
	"strings"
	"testing"
)

func TestBuildTagPatch(t *testing.T) {
	list := `{"Id":"i-1","Tags":[{"Key":"Name","Value":"web"},{"Key":"Env","Value":"dev"}]}`
	mapped := `{"Id":"i-1","Tags":{"Name":"web","Env":"dev"}}`
	cases := []struct {
		name    string
		current string
		spec    TagSpec
		want    string // exact patch document; "" = no-op
		wantErr string
	}{
		{
			name:    "list set replaces matching element value",
			current: list,
			spec:    TagSpec{Key: "Env", Value: "prod"},
			want:    `[{"op":"replace","path":"/Tags/1/Value","value":"prod"}]`,
		},
		{
			name:    "list set appends absent key",
			current: list,
			spec:    TagSpec{Key: "Team", Value: "blue"},
			want:    `[{"op":"add","path":"/Tags/-","value":{"Key":"Team","Value":"blue"}}]`,
		},
		{
			name:    "list set already equal is a no-op",
			current: list,
			spec:    TagSpec{Key: "Env", Value: "dev"},
			want:    "",
		},
		{
			name:    "list remove drops matching element",
			current: list,
			spec:    TagSpec{Remove: true, Key: "Name"},
			want:    `[{"op":"remove","path":"/Tags/0"}]`,
		},
		{
			name:    "remove last tag leaves the empty list",
			current: `{"Id":"i-1","Tags":[{"Key":"Name","Value":"web"}]}`,
			spec:    TagSpec{Remove: true, Key: "Name"},
			want:    `[{"op":"remove","path":"/Tags/0"}]`,
		},
		{
			name:    "list remove of duplicate keys is descending",
			current: `{"Tags":[{"Key":"X","Value":"1"},{"Key":"Y","Value":"2"},{"Key":"X","Value":"3"}]}`,
			spec:    TagSpec{Remove: true, Key: "X"},
			want:    `[{"op":"remove","path":"/Tags/2"},{"op":"remove","path":"/Tags/0"}]`,
		},
		{
			name:    "list remove absent key is a no-op",
			current: list,
			spec:    TagSpec{Remove: true, Key: "Team"},
			want:    "",
		},
		{
			name:    "list element without value field gains one",
			current: `{"Tags":[{"Key":"Name"}]}`,
			spec:    TagSpec{Key: "Name", Value: "web"},
			want:    `[{"op":"add","path":"/Tags/0/Value","value":"web"}]`,
		},
		{
			name:    "list element value field casing preserved",
			current: `{"Tags":[{"key":"Name","value":"web"}]}`,
			spec:    TagSpec{Key: "Name", Value: "api"},
			want:    `[{"op":"replace","path":"/Tags/0/value","value":"api"}]`,
		},
		{
			name:    "map set replaces existing member",
			current: mapped,
			spec:    TagSpec{Key: "Env", Value: "prod"},
			want:    `[{"op":"replace","path":"/Tags/Env","value":"prod"}]`,
		},
		{
			name:    "map set adds absent member",
			current: mapped,
			spec:    TagSpec{Key: "Team", Value: "blue"},
			want:    `[{"op":"add","path":"/Tags/Team","value":"blue"}]`,
		},
		{
			name:    "map set already equal is a no-op",
			current: mapped,
			spec:    TagSpec{Key: "Env", Value: "dev"},
			want:    "",
		},
		{
			name:    "map remove drops member",
			current: mapped,
			spec:    TagSpec{Remove: true, Key: "Env"},
			want:    `[{"op":"remove","path":"/Tags/Env"}]`,
		},
		{
			name:    "map remove absent key is a no-op",
			current: mapped,
			spec:    TagSpec{Remove: true, Key: "Team"},
			want:    "",
		},
		{
			name:    "map key with slash is pointer-escaped",
			current: `{"Tags":{"a/b":"x"}}`,
			spec:    TagSpec{Remove: true, Key: "a/b"},
			want:    `[{"op":"remove","path":"/Tags/a~1b"}]`,
		},
		{
			name:    "absent tags set creates the canonical list shape",
			current: `{"Id":"i-1"}`,
			spec:    TagSpec{Key: "Team", Value: "blue"},
			want:    `[{"op":"add","path":"/Tags","value":[{"Key":"Team","Value":"blue"}]}]`,
		},
		{
			name:    "absent tags remove is a no-op",
			current: `{"Id":"i-1"}`,
			spec:    TagSpec{Remove: true, Key: "Team"},
			want:    "",
		},
		{
			name:    "null tags set recreates the member in place",
			current: `{"Id":"i-1","tags":null}`,
			spec:    TagSpec{Key: "Team", Value: "blue"},
			want:    `[{"op":"add","path":"/tags","value":[{"Key":"Team","Value":"blue"}]}]`,
		},
		{
			name:    "non-string set value is normalized to string",
			current: `{"Tags":{"Port":8080}}`,
			spec:    TagSpec{Key: "Port", Value: "8080"},
			want:    `[{"op":"replace","path":"/Tags/Port","value":"8080"}]`,
		},
		{
			name:    "empty key is rejected",
			current: list,
			spec:    TagSpec{Key: ""},
			wantErr: "tag key is required",
		},
		{
			name:    "unparseable current state is rejected",
			current: `not json`,
			spec:    TagSpec{Key: "Team", Value: "blue"},
			wantErr: "current state is not a JSON object",
		},
		{
			name:    "unsupported tags shape is rejected",
			current: `{"Tags":"prod"}`,
			spec:    TagSpec{Key: "Team", Value: "blue"},
			wantErr: "unsupported shape",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BuildTagPatch(tc.current, tc.spec)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("BuildTagPatch: %v", err)
			}
			if got != tc.want {
				t.Errorf("patch = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestTagSpecDescribe(t *testing.T) {
	if got := (TagSpec{Key: "Team", Value: "blue"}).Describe(); got != `set tag "Team" = "blue"` {
		t.Errorf("set describe = %q", got)
	}
	if got := (TagSpec{Remove: true, Key: "Team"}).Describe(); got != `remove tag "Team"` {
		t.Errorf("remove describe = %q", got)
	}
}

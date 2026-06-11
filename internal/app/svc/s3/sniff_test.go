package s3

import (
	"strings"
	"testing"
)

func TestSniffRender(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		want        ObjectRender
	}{
		{"declared-json", "application/json", `{"a":1}`, RenderJSON},
		{"json-body-generic-ct", "application/octet-stream", `[1,2,3]`, RenderJSON},
		{"declared-text", "text/plain", "hello world", RenderText},
		{"yaml-suffix-text", "application/x-yaml", "a: 1\nb: 2\n", RenderText},
		{"plain-text-generic-ct", "", "just some words\nno braces here", RenderText},
		{"binary-nul", "application/octet-stream", "abc\x00\x01\x02def", RenderHex},
		{"declared-png", "image/png", "\x89PNG\r\n\x1a\n", RenderHex},
		{"bare-scalar-not-json", "", "42", RenderText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sniffRender(tc.contentType, []byte(tc.body))
			if got != tc.want {
				t.Fatalf("sniffRender(%q, %q) = %v, want %v", tc.contentType, tc.body, got, tc.want)
			}
		})
	}
}

func TestHexDumpLayout(t *testing.T) {
	out := hexDump([]byte("AB\x00\xff"))
	if !strings.Contains(out, "00000000") {
		t.Fatalf("hex dump should have an offset column: %q", out)
	}
	if !strings.Contains(out, "41 42") {
		t.Fatalf("hex dump should encode 'AB' as 41 42: %q", out)
	}
	// Non-printable bytes render as '.' in the ASCII gutter; 'A','B' stay.
	if !strings.Contains(out, "|AB..|") {
		t.Fatalf("ascii gutter should be |AB..|: %q", out)
	}
}

func TestHexDumpTruncates(t *testing.T) {
	big := make([]byte, HexDumpBytes+512)
	out := hexDump(big)
	if !strings.Contains(out, "truncated to first") {
		t.Fatalf("oversize hex dump should note truncation: %q", out[len(out)-80:])
	}
}

func TestRenderBodyJSONExpandsShapes(t *testing.T) {
	// An IAM-policy-shaped embedded string should expand through the props
	// shape-detector path when rendered as JSON.
	body := `{"PolicyDocument":"{\"Statement\":[{\"Effect\":\"Allow\"}]}"}`
	out := renderBody(RenderJSON, []byte(body))
	if !strings.Contains(out, "Effect") || !strings.Contains(out, "Allow") {
		t.Fatalf("JSON render should expand the embedded policy: %q", out)
	}
	// The expansion is a nested block, not the escaped one-line string.
	if strings.Contains(out, `\"Statement\"`) {
		t.Fatalf("embedded policy should be expanded, not shown escaped: %q", out)
	}
}

package s3

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"
)

// sniffRender chooses how to render an object's body from its declared
// content-type plus a magic-byte sniff of the head. JSON (by type or by a
// successful parse) renders through the props JSON path; valid UTF-8 text
// renders verbatim; anything else gets a hex head dump.
//
// The declared content-type is advisory: S3 frequently reports
// application/octet-stream for text, so a parse/UTF-8 probe of the bytes wins
// when the type is generic or absent.
func sniffRender(contentType string, body []byte) ObjectRender {
	ct := normalizeContentType(contentType)

	// Definite JSON: declared JSON type OR a full parse of a JSON document.
	if isJSONContentType(ct) || looksLikeJSON(body) {
		return RenderJSON
	}
	// Declared textual types render as text when the bytes are valid UTF-8.
	if isTextContentType(ct) && utf8.Valid(body) {
		return RenderText
	}
	// Generic/unknown type: fall back to a content probe. http.DetectContentType
	// classifies the head; valid-UTF-8 text with no NUL bytes renders as text.
	if ct == "" || ct == "application/octet-stream" {
		if isProbablyText(body) {
			return RenderText
		}
		return RenderHex
	}
	// A declared binary type (image/*, application/zip, …): hex head.
	return RenderHex
}

// normalizeContentType strips parameters (charset, boundary) and lowercases.
func normalizeContentType(ct string) string {
	ct = strings.TrimSpace(strings.ToLower(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct
}

func isJSONContentType(ct string) bool {
	return ct == "application/json" || strings.HasSuffix(ct, "+json")
}

func isTextContentType(ct string) bool {
	if strings.HasPrefix(ct, "text/") {
		return true
	}
	switch ct {
	case "application/xml", "application/yaml", "application/x-yaml",
		"application/javascript", "application/x-sh", "application/toml",
		"application/csv":
		return true
	}
	return strings.HasSuffix(ct, "+xml")
}

// looksLikeJSON reports whether body is a complete JSON object or array. A bare
// scalar (e.g. a number, or a plain quoted word) is NOT treated as JSON so plain
// text files do not flip to the JSON renderer.
func looksLikeJSON(body []byte) bool {
	trimmed := strings.TrimSpace(string(body))
	if len(trimmed) == 0 {
		return false
	}
	if trimmed[0] != '{' && trimmed[0] != '[' {
		return false
	}
	return json.Valid([]byte(trimmed))
}

// isProbablyText reports whether body is most likely human-readable text: valid
// UTF-8, no NUL bytes, and http.DetectContentType does not call it binary.
func isProbablyText(body []byte) bool {
	if !utf8.Valid(body) {
		return false
	}
	for _, b := range body {
		if b == 0x00 {
			return false
		}
	}
	detected := normalizeContentType(http.DetectContentType(body))
	return strings.HasPrefix(detected, "text/") || isJSONContentType(detected)
}

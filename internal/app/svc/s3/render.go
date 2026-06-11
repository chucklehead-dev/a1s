package s3

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/props"
)

// HexDumpBytes is the maximum number of bytes shown in a binary object's hex
// head dump.
const HexDumpBytes = 4096

// renderBody formats an object body for the viewer per the chosen render mode.
// JSON is pretty-printed through the props display path (shape-detector
// expansion applies); text renders verbatim; binary renders as a hex head dump.
func renderBody(render ObjectRender, body []byte) string {
	switch render {
	case RenderJSON:
		return props.PropertiesToDisplayYAML(string(body))
	case RenderText:
		return string(body)
	case RenderHex:
		return hexDump(body)
	default:
		return string(body)
	}
}

// formatMetadata renders an object's HeadObject metadata as an aligned key:
// value block for the props (`y`) detail. User metadata (x-amz-meta-*) is
// listed last, sorted for stable display.
func formatMetadata(m ObjectMetadata) string {
	var b strings.Builder
	writeMetaLine(&b, "ContentType", m.ContentType)
	writeMetaLine(&b, "ContentLength", fmt.Sprintf("%d", m.ContentLength))
	writeMetaLine(&b, "ETag", strings.Trim(m.ETag, `"`))
	writeMetaLine(&b, "StorageClass", m.StorageClass)
	writeMetaLine(&b, "ServerSideEncryption", m.ServerSideEncryption)
	if !m.LastModified.IsZero() {
		writeMetaLine(&b, "LastModified", m.LastModified.UTC().Format("2006-01-02 15:04:05 MST"))
	}
	if len(m.UserMetadata) > 0 {
		b.WriteString("\nUserMetadata:\n")
		keys := make([]string, 0, len(m.UserMetadata))
		for k := range m.UserMetadata {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s: %s\n", k, m.UserMetadata[k])
		}
	}
	return b.String()
}

func writeMetaLine(b *strings.Builder, label, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(b, "%s: %s\n", label, value)
}

// hexDump renders up to HexDumpBytes of body as an offset / hex / ASCII table,
// 16 bytes per row (the classic `hexdump -C` layout), with a trailing note when
// the body was truncated.
func hexDump(body []byte) string {
	head := body
	truncated := false
	if len(head) > HexDumpBytes {
		head = head[:HexDumpBytes]
		truncated = true
	}
	var b strings.Builder
	for off := 0; off < len(head); off += 16 {
		end := off + 16
		if end > len(head) {
			end = len(head)
		}
		row := head[off:end]
		fmt.Fprintf(&b, "%08x  ", off)
		// hex columns (two 8-byte groups)
		for i := 0; i < 16; i++ {
			if i == 8 {
				b.WriteByte(' ')
			}
			if i < len(row) {
				b.WriteString(hex.EncodeToString(row[i : i+1]))
				b.WriteByte(' ')
			} else {
				b.WriteString("   ")
			}
		}
		b.WriteString(" |")
		for _, c := range row {
			if c >= 0x20 && c <= 0x7e {
				b.WriteByte(c)
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteString("|\n")
	}
	if truncated {
		fmt.Fprintf(&b, "\n… binary truncated to first %d bytes", HexDumpBytes)
	}
	return b.String()
}

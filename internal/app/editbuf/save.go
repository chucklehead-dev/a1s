package editbuf

// Save-to-file helpers shared by the produce/event surfaces (feature (e), A1):
// the SQS message / Kinesis record / DynamoDB item save and the event-stream
// "save visible events" action all bind through km.Save (ctrl+s) and write the
// selected/visible payload to an operator-chosen path. The write is a READ
// action — no AWS call, no read-only gate — but it carries the same ownership
// care as the resource-list export (mutate.StartAllPropertiesExportJob): create
// with O_EXCL so a save never silently clobbers an existing file.

import (
	"os"
	"strings"
)

// WriteNewFile writes body to path, refusing to overwrite an existing file
// (O_EXCL). The caller surfaces the error as a status line. 0o644 matches the
// export job's mode; the save is non-sensitive (message/record/item bodies the
// operator already sees on screen).
func WriteNewFile(path string, body []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(body); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// SaveSlug lowercases and dash-joins a name for a default save filename: the
// same slug shape as mutate.ExportSlug, kept here so the save surfaces do not
// depend on the mutate cluster. Empty or all-separator input yields "save".
func SaveSlug(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "save"
	}
	return out
}

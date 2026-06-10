// Package editbuf holds the pure helpers behind the edit-in-$EDITOR flows:
// building the editor command, managing the temp file, and annotating
// validation errors into the buffer on a reopen. Everything is pure (no
// model state) so it unit-tests without launching an editor.
package editbuf

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"strings"
)

// The create flow edits a YAML document in the user's $EDITOR (k9s-style). These
// helpers build the editor command, manage the temp file, and annotate validation
// errors into the buffer on a reopen. They are deliberately small and pure (no
// model state) so they unit-test without launching an editor.

// Sentinel delimiters bounding the validation-error block AnnotateErrors writes
// to the top of the buffer. StripErrorBlock removes exactly this block before the
// next validation so annotations never accumulate across reopens.
const (
	ErrBlockStart = "# === a1s validation errors — fix the document below ==="
	ErrBlockEnd   = "# === end errors ==="
)

// Command builds the *exec.Cmd that edits path. It honors $EDITOR (then
// $VISUAL), splitting on whitespace so a multi-word command like "code --wait"
// works, and falls back to "vi". The path is always the final argument.
func Command(path string) *exec.Cmd {
	ed := strings.TrimSpace(os.Getenv("EDITOR"))
	if ed == "" {
		ed = strings.TrimSpace(os.Getenv("VISUAL"))
	}
	if ed == "" {
		ed = "vi"
	}
	fields := strings.Fields(ed)
	args := append(fields[1:], path)
	return exec.Command(fields[0], args...)
}

// WriteTempFile writes content to a new temp file (mode 0600) named
// "a1s-<kind>-*.yaml" and returns its path. kind ("create" / "edit") namespaces
// the create and edit flows' temp files so removeIfTemp can recognise both while
// still refusing to delete unrelated paths. The caller removes the file on every
// terminal path of its flow.
func WriteTempFile(kind, content string) (string, error) {
	f, err := os.CreateTemp("", "a1s-"+kind+"-*.yaml")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := os.Chmod(f.Name(), 0o600); err != nil {
		// best-effort; CreateTemp already makes it 0600 on most platforms
		_ = err
	}
	if _, err := f.WriteString(content); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// StripErrorBlock removes a leading a1s validation-error block from the buffer so
// re-validation sees only the user's document. A buffer that doesn't start with
// the block is returned unchanged.
func StripErrorBlock(body string) string {
	if !strings.HasPrefix(body, ErrBlockStart) {
		return body
	}
	if i := strings.Index(body, ErrBlockEnd); i >= 0 {
		return strings.TrimPrefix(body[i+len(ErrBlockEnd):], "\n")
	}
	return body
}

// AnnotateErrors prepends a commented validation-error block above body so the
// reopened editor shows what to fix. errMsg may be multi-line; each line is
// turned into a YAML comment.
func AnnotateErrors(body, errMsg string) string {
	var b strings.Builder
	b.WriteString(ErrBlockStart)
	b.WriteByte('\n')
	for _, line := range strings.Split(strings.TrimRight(errMsg, "\n"), "\n") {
		b.WriteString("# ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString(ErrBlockEnd)
	b.WriteByte('\n')
	b.WriteString(body)
	return b.String()
}

// BodyHash is a stable hash of the user's document (whitespace-trimmed), used to
// detect "closed the editor without changing anything" after an errored reopen,
// which cancels the create instead of looping forever.
func BodyHash(body string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(body)))
	return hex.EncodeToString(sum[:])
}

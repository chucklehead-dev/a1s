package main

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

// Sentinel delimiters bounding the validation-error block annotateErrors writes
// to the top of the buffer. stripErrorBlock removes exactly this block before the
// next validation so annotations never accumulate across reopens.
const (
	errBlockStart = "# === a1s validation errors — fix the document below ==="
	errBlockEnd   = "# === end errors ==="
)

// editorCommand builds the *exec.Cmd that edits path. It honors $EDITOR (then
// $VISUAL), splitting on whitespace so a multi-word command like "code --wait"
// works, and falls back to "vi". The path is always the final argument.
func editorCommand(path string) *exec.Cmd {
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

// writeResourceTempFile writes content to a new temp file (mode 0600) named
// "a1s-<kind>-*.yaml" and returns its path. kind ("create" / "edit") namespaces
// the create and edit flows' temp files so removeIfTemp can recognise both while
// still refusing to delete unrelated paths. The caller removes the file on every
// terminal path of its flow.
func writeResourceTempFile(kind, content string) (string, error) {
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

// writeCreateTempFile / writeEditTempFile are the per-flow wrappers over
// writeResourceTempFile.
func writeCreateTempFile(content string) (string, error) {
	return writeResourceTempFile("create", content)
}
func writeEditTempFile(content string) (string, error) { return writeResourceTempFile("edit", content) }

// stripErrorBlock removes a leading a1s validation-error block from the buffer so
// re-validation sees only the user's document. A buffer that doesn't start with
// the block is returned unchanged.
func stripErrorBlock(body string) string {
	if !strings.HasPrefix(body, errBlockStart) {
		return body
	}
	if i := strings.Index(body, errBlockEnd); i >= 0 {
		return strings.TrimPrefix(body[i+len(errBlockEnd):], "\n")
	}
	return body
}

// annotateErrors prepends a commented validation-error block above body so the
// reopened editor shows what to fix. errMsg may be multi-line; each line is
// turned into a YAML comment.
func annotateErrors(body, errMsg string) string {
	var b strings.Builder
	b.WriteString(errBlockStart)
	b.WriteByte('\n')
	for _, line := range strings.Split(strings.TrimRight(errMsg, "\n"), "\n") {
		b.WriteString("# ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString(errBlockEnd)
	b.WriteByte('\n')
	b.WriteString(body)
	return b.String()
}

// bodyHash is a stable hash of the user's document (whitespace-trimmed), used to
// detect "closed the editor without changing anything" after an errored reopen,
// which cancels the create instead of looping forever.
func bodyHash(body string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(body)))
	return hex.EncodeToString(sum[:])
}

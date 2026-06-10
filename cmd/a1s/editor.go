package main

import "github.com/chucklehead-dev/a1s/internal/app/editbuf"

// writeCreateTempFile / writeEditTempFile are the per-flow wrappers over
// editbuf.WriteTempFile; the pure editor helpers live in internal/app/editbuf.
func writeCreateTempFile(content string) (string, error) {
	return editbuf.WriteTempFile("create", content)
}

func writeEditTempFile(content string) (string, error) {
	return editbuf.WriteTempFile("edit", content)
}

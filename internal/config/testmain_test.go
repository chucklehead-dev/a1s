package config

import (
	"os"
	"path/filepath"
	"testing"

	"hegel.dev/go/hegel"
)

func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "a1s-hegel-*")
	if err != nil {
		panic(err)
	}
	hegel.SetHegelDirectory(filepath.Join(root, ".hegel"))
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}

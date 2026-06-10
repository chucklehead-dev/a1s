package config

// This file owns sensitive credential persistence: the CredStore seam and the
// file-backed implementation that writes credentials.yaml atomically with
// 0600 perms. Value types and validity live in creds.go; the age encryption
// helpers live in credcrypto.go.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
	"gopkg.in/yaml.v3"
)

// Credential store errors are intentionally exported so startup and TUI flows can
// distinguish "prompt for a passphrase" from broken/corrupt files.
var (
	ErrCredentialsLocked              = errors.New("credentials are encrypted; passphrase required")
	ErrCredentialsNeedPassphrase      = errors.New("credentials passphrase required before saving sensitive material")
	ErrUnsupportedPlaintextCredential = errors.New("plaintext credentials are not supported; delete credentials.yaml or run \"a1s --reset-config\"")
)

// CredStore is the seam behind which sensitive material lives. fileCredStore
// stores non-empty credentials as an age-encrypted YAML payload and writes
// atomically with 0600 perms. A keychain-backed implementation can replace it
// without touching callers.
type CredStore interface {
	Load() (Creds, error)
	Save(Creds) error
	Encrypted() (bool, error)
	HasPassphrase() bool
	SetPassphrase(string) error
	Unlock(string) error
}

// fileCredStore persists Creds to credentials.yaml with 0600 perms.
type fileCredStore struct {
	dir        string
	passphrase string
}

func (f *fileCredStore) path() string { return filepath.Join(f.dir, "credentials.yaml") }

type encryptedCredsFile struct {
	Version int    `yaml:"version"`
	Age     string `yaml:"age"`
}

const encryptedCredsFileVersion = 1

func (f *fileCredStore) Load() (Creds, error) {
	var creds Creds
	data, err := os.ReadFile(f.path())
	if err != nil {
		if os.IsNotExist(err) {
			return creds, nil
		}
		return creds, fmt.Errorf("read credentials: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return creds, nil
	}
	var encrypted encryptedCredsFile
	if err := yaml.Unmarshal(data, &encrypted); err != nil {
		return creds, fmt.Errorf("parse credentials envelope: %w", err)
	}
	if encrypted.Age != "" {
		if f.passphrase == "" {
			return creds, ErrCredentialsLocked
		}
		plain, err := decryptCredsPayload(encrypted.Age, f.passphrase)
		if err != nil {
			return creds, fmt.Errorf("decrypt credentials: %w", err)
		}
		if err := yaml.Unmarshal(plain, &creds); err != nil {
			return creds, fmt.Errorf("parse decrypted credentials: %w", err)
		}
		return creds, nil
	}
	if err := yaml.Unmarshal(data, &creds); err != nil {
		return creds, fmt.Errorf("parse credentials: %w", err)
	}
	if !creds.IsZero() {
		return Creds{}, ErrUnsupportedPlaintextCredential
	}
	return creds, nil
}

// Encrypted reports whether credentials.yaml contains an encrypted payload.
func (f *fileCredStore) Encrypted() (bool, error) {
	data, err := os.ReadFile(f.path())
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read credentials: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return false, nil
	}
	var encrypted encryptedCredsFile
	if err := yaml.Unmarshal(data, &encrypted); err != nil {
		return false, fmt.Errorf("parse credentials envelope: %w", err)
	}
	return encrypted.Age != "", nil
}

func (f *fileCredStore) HasPassphrase() bool {
	return f.passphrase != ""
}

func (f *fileCredStore) SetPassphrase(passphrase string) error {
	if _, err := age.NewScryptRecipient(passphrase); err != nil {
		return err
	}
	f.passphrase = passphrase
	return nil
}

func (f *fileCredStore) Unlock(passphrase string) error {
	if err := f.SetPassphrase(passphrase); err != nil {
		return err
	}
	if encrypted, err := f.Encrypted(); err != nil {
		f.passphrase = ""
		return err
	} else if encrypted {
		if _, err := f.Load(); err != nil {
			f.passphrase = ""
			return err
		}
	}
	return nil
}

// Save writes credentials atomically and with 0600 perms from the start. Non-empty
// credentials are first age-encrypted with the in-memory passphrase; zero-value
// credentials deliberately remain plaintext/empty so reset and fresh installs do
// not require a passphrase.
func (f *fileCredStore) Save(creds Creds) error {
	data, err := f.marshalCreds(creds)
	if err != nil {
		return err
	}
	return f.writeAtomically(data)
}

func (f *fileCredStore) marshalCreds(creds Creds) ([]byte, error) {
	if creds.IsZero() {
		return yaml.Marshal(creds)
	}
	if f.passphrase == "" {
		return nil, ErrCredentialsNeedPassphrase
	}
	plain, err := yaml.Marshal(creds)
	if err != nil {
		return nil, fmt.Errorf("encode credentials: %w", err)
	}
	encrypted, err := encryptCredsPayload(plain, f.passphrase)
	if err != nil {
		return nil, err
	}
	data, err := yaml.Marshal(encryptedCredsFile{
		Version: encryptedCredsFileVersion,
		Age:     encrypted,
	})
	if err != nil {
		return nil, fmt.Errorf("encode credentials envelope: %w", err)
	}
	return data, nil
}

func (f *fileCredStore) writeAtomically(data []byte) error {
	tmp, err := os.CreateTemp(f.dir, "credentials-*.yaml.tmp")
	if err != nil {
		return fmt.Errorf("create temp credentials: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once the rename succeeds; cleans up on any error path
	// os.CreateTemp already opens at 0600, but set it explicitly so the perms are
	// guaranteed regardless of the process umask.
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp credentials: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write credentials: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync credentials: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close credentials: %w", err)
	}
	if err := os.Rename(tmpName, f.path()); err != nil {
		return fmt.Errorf("rename credentials: %w", err)
	}
	return nil
}

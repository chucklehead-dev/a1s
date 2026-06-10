package config

// This file owns the age passphrase encryption of the credentials payload.
// Only credstore.go calls these helpers.

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
	"filippo.io/age/armor"
)

func encryptCredsPayload(plain []byte, passphrase string) (string, error) {
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	armored := armor.NewWriter(&buf)
	w, err := age.Encrypt(armored, recipient)
	if err != nil {
		_ = armored.Close()
		return "", fmt.Errorf("encrypt credentials: %w", err)
	}
	if _, err := w.Write(plain); err != nil {
		_ = w.Close()
		_ = armored.Close()
		return "", fmt.Errorf("encrypt credentials: %w", err)
	}
	if err := w.Close(); err != nil {
		_ = armored.Close()
		return "", fmt.Errorf("encrypt credentials: %w", err)
	}
	if err := armored.Close(); err != nil {
		return "", fmt.Errorf("armor credentials: %w", err)
	}
	return buf.String(), nil
}

func decryptCredsPayload(encrypted, passphrase string) ([]byte, error) {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(armor.NewReader(strings.NewReader(encrypted)), identity)
	if err != nil {
		return nil, err
	}
	plain, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read decrypted credentials: %w", err)
	}
	return plain, nil
}

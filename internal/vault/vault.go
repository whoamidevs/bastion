// Package vault keeps secrets the user chose to remember (server passwords,
// key passphrases) in the operating system's own store: Keychain on macOS,
// Secret Service on Linux, Credential Manager on Windows. Nothing is written
// to Bastion's config files.
package vault

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const service = "bastion"

// Get returns the stored secret for key and whether one exists.
func Get(key string) (string, bool, error) {
	s, err := keyring.Get(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return s, true, nil
}

// Set stores (or replaces) the secret for key.
func Set(key, secret string) error { return keyring.Set(service, key, secret) }

// Delete removes the secret for key; a missing key is not an error.
func Delete(key string) error {
	err := keyring.Delete(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

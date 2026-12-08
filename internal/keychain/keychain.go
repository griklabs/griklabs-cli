// Package keychain keeps the API key in the operating system's keychain, one
// per domain. It is the only importer of go-keyring.
package keychain

import (
	"errors"

	keyring "github.com/zalando/go-keyring"
)

const service = "griklabs-cli"

var (
	// ErrNotFound means no key is stored for the domain.
	ErrNotFound = errors.New("no stored API key")
	// ErrUnavailable means the keychain failed or cannot be used. The library's
	// own error is dropped: it can contain the key.
	ErrUnavailable = errors.New("cannot use the system keychain: set GRIKLABS_API_KEY instead")
)

// lib is the library's three calls; tests replace it to fail read-backs.
var lib = struct {
	get    func(service, user string) (string, error)
	set    func(service, user, password string) error
	delete func(service, user string) error
}{keyring.Get, keyring.Set, keyring.Delete}

// Store is the system keychain. The user of each entry is the domain.
type Store struct{}

// Get returns the key stored for domain.
func (Store) Get(domain string) (string, error) {
	k, err := lib.get(service, domain)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", ErrUnavailable
	}
	return k, nil
}

// Set stores key for domain and reads it back: the library can report success
// when the user dismissed a keychain prompt.
func (s Store) Set(domain, key string) error {
	if err := lib.set(service, domain, key); err != nil {
		return ErrUnavailable
	}
	got, err := s.Get(domain)
	if err != nil || got != key {
		return ErrUnavailable
	}
	return nil
}

// Delete removes the key for domain; a missing key is success. It then reads
// back and requires the key to be gone.
func (s Store) Delete(domain string) error {
	if err := lib.delete(service, domain); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return ErrUnavailable
	}
	if _, err := s.Get(domain); !errors.Is(err, ErrNotFound) {
		return ErrUnavailable
	}
	return nil
}

// checkUser names the entry Check uses. It cannot be a domain.
const checkUser = "_check"

// Check reports whether the keychain works: it writes, reads back and deletes
// a dummy entry. No real entry is touched.
func (s Store) Check() error {
	if err := s.Set(checkUser, "check"); err != nil {
		return err
	}
	return s.Delete(checkUser)
}

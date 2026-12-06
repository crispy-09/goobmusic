//go:build !darwin

package keychain

import (
	"encoding/base64"
	"errors"

	"github.com/zalando/go-keyring"
)

// Linux (Secret Service) and Windows (Credential Manager), through go-keyring. Built, not run.

func Set(account string, data []byte) error {
	return keyring.Set(Service, account, base64.StdEncoding.EncodeToString(data))
}

func Get(account string) ([]byte, error) {
	s, err := keyring.Get(Service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(s)
}

func Delete(account string) error {
	if err := keyring.Delete(Service, account); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

// Package keychain keeps the server login in the system's credential store: the login keychain on macOS, the
// Secret Service (GNOME Keyring, KWallet) on Linux, the Credential Manager on Windows. Never in a file.
package keychain

import "errors"

// ErrNotFound means nothing is stored.
var ErrNotFound = errors.New("nothing stored")

// Service is the item's service name.
const Service = "dev.goob.music"

package keychain

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

// Uses a test account in the system's real keychain (and removes it again), so it runs only when asked:
// GOOBMUSIC_TEST_KEYCHAIN=1 go test ./internal/keychain
func TestRoundTrip(t *testing.T) {
	if os.Getenv("GOOBMUSIC_TEST_KEYCHAIN") != "1" {
		t.Skip("writes to the system keychain; set GOOBMUSIC_TEST_KEYCHAIN=1 to run it")
	}
	const acct = "goobmusic-test-account"
	Delete(acct)
	if _, err := Get(acct); !errors.Is(err, ErrNotFound) {
		t.Fatalf("before: %v", err)
	}
	if err := Set(acct, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := Set(acct, []byte(`{"a":2}`)); err != nil {
		t.Fatal(err)
	}
	got, err := Get(acct)
	if err != nil || !bytes.Equal(got, []byte(`{"a":2}`)) {
		t.Fatalf("got %s %v", got, err)
	}
	if err := Delete(acct); err != nil {
		t.Fatal(err)
	}
	if _, err := Get(acct); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after: %v", err)
	}
}

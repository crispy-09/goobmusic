package keychain

import (
	"bytes"
	"errors"
	"testing"
)

// Uses a test account in the login keychain and removes it again.
func TestRoundTrip(t *testing.T) {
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

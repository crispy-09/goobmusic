package main

import "testing"

// Only web pages open in the browser.
func TestOpenWebOnlyHTTP(t *testing.T) {
	var opened []string
	open := func(u string) error { opened = append(opened, u); return nil }
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "smb://x/y", "/Applications/Calculator.app", "https://", ""} {
		if openWeb(open, bad) == nil {
			t.Errorf("%q was opened", bad)
		}
	}
	if err := openWeb(open, "https://www.last.fm/api/auth/?api_key=k&token=t"); err != nil || len(opened) != 1 {
		t.Errorf("the approval page: %v %v", err, opened)
	}
}

// Development builds keep the scrobbling logins in memory: "file:" holds only the server login in its one file.
func TestScrobbleStoreForDevelopment(t *testing.T) {
	if scrobbleStore("memory") != nil || scrobbleStore("file:/tmp/x") != nil {
		t.Error("a development keychain mode uses the system keychain")
	}
	if scrobbleStore("") == nil {
		t.Error("the normal build keeps no logins")
	}
}

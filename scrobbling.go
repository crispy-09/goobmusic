package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"goobmusic/internal/core"
	"goobmusic/internal/scrobble"
)

// Scrobbling is the service behind Settings > Playback > Scrobbling: ListenBrainz and Last.fm (internal/scrobble).
// Secrets come in once through Connect… and go to the keychain; nothing the page gets back holds one. Changes
// are announced with the event "scrobble:changed"; the page then asks for Status.
type Scrobbling struct {
	m *scrobble.Manager
	// openURL opens a page in the user's browser (Last.fm's approval page)
	openURL func(string) error
}

func (s *Scrobbling) Status() scrobble.Status { return s.m.Status() }

// ConnectListenBrainz checks the token (at server, "" for ListenBrainz itself) and keeps it; it returns the
// account's name.
func (s *Scrobbling) ConnectListenBrainz(server, token string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.m.ConnectListenBrainz(ctx, server, token)
}

// StartLastfm asks Last.fm for a sign-in with the user's own API key and secret, and opens the page where the user
// approves GoobMusic. FinishLastfm completes it.
func (s *Scrobbling) StartLastfm(key, secret string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	page, err := s.m.StartLastfm(ctx, key, secret)
	if err != nil {
		return err
	}
	if err := openWeb(s.openURL, page); err != nil {
		s.m.CancelLastfm()
		return errors.New("Couldn't open the browser.")
	}
	return nil
}

func (s *Scrobbling) FinishLastfm() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.m.FinishLastfm(ctx)
}

func (s *Scrobbling) CancelLastfm() { s.m.CancelLastfm() }

// Disconnect forgets the login of "listenbrainz" or "lastfm", and the listens still waiting for it.
func (s *Scrobbling) Disconnect(service string) error { return s.m.Disconnect(service) }

// openWeb opens an http or https address in the browser; anything else is refused.
func openWeb(open func(string) error, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("not a web address")
	}
	return open(u.String())
}

// scrobbleStore is where the scrobbling logins are kept: the keychain, or memory for development builds
// (GOOBMUSIC_KEYCHAIN=memory, and file:, whose single file holds only the server login).
func scrobbleStore(mode string) scrobble.Store {
	if mode == "memory" || strings.HasPrefix(mode, "file:") {
		return nil
	}
	return core.SystemKeychain{}
}

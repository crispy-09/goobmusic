package scrobble

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"goobmusic/internal/subsonic"
)

// Fakes of ListenBrainz and Last.fm on loopback. Nothing here reaches the real services; the tokens and keys are
// made up.
const (
	lbToken   = "fake-lb-token-0123456789"
	lfKey     = "fakekey0123456789abcdef"
	lfSecret  = "fakesecret0123456789abcd"
	lfSession = "fakesession0123456789ab"
)

type lbFake struct {
	srv  *httptest.Server
	mu   sync.Mutex
	down bool
	// status answers submissions with this status while > 0 (and this many times)
	status, statusTimes int
	resetIn             string
	reject              string // a track_name refused with 400
	subs                []lbSubmission
	userAgents          []string
}

func newLBFake(t *testing.T) *lbFake {
	f := &lbFake{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.userAgents = append(f.userAgents, r.UserAgent())
		if f.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Header.Get("Authorization") != "Token "+lbToken {
			if r.URL.Path == "/1/validate-token" {
				json.NewEncoder(w).Encode(map[string]any{"code": 200, "valid": false})
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/1/validate-token":
			json.NewEncoder(w).Encode(map[string]any{"code": 200, "valid": true, "user_name": "test-user"})
		case "/1/submit-listens":
			if f.statusTimes > 0 {
				f.statusTimes--
				if f.resetIn != "" {
					w.Header().Set("X-RateLimit-Remaining", "0")
					w.Header().Set("X-RateLimit-Reset-In", f.resetIn)
				}
				w.WriteHeader(f.status)
				return
			}
			var s lbSubmission
			if json.NewDecoder(r.Body).Decode(&s) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			for _, l := range s.Payload {
				if f.reject != "" && l.Meta.Track == f.reject {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			f.subs = append(f.subs, s)
			w.Header().Set("X-RateLimit-Remaining", "50")
			w.Header().Set("X-RateLimit-Reset-In", "10")
			json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *lbFake) submissions() []lbSubmission {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]lbSubmission(nil), f.subs...)
}

func (f *lbFake) listens() (n int) {
	for _, s := range f.submissions() {
		if s.Type != "playing_now" {
			n += len(s.Payload)
		}
	}
	return n
}

func (f *lbFake) set(fn func(f *lbFake)) {
	f.mu.Lock()
	fn(f)
	f.mu.Unlock()
}

type logBuf struct {
	mu    sync.Mutex
	lines []string
}

func (l *logBuf) Logf(format string, args ...any) {
	l.mu.Lock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
	l.mu.Unlock()
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func newManager(t *testing.T, o Options) (*Manager, *logBuf) {
	t.Helper()
	logs := &logBuf{}
	o.Logf = logs.Logf
	if o.MinBackoff == 0 {
		o.MinBackoff = 100 * time.Millisecond
	}
	if o.MaxBackoff == 0 {
		o.MaxBackoff = 400 * time.Millisecond
	}
	m := New(o)
	t.Cleanup(m.Close)
	return m, logs
}

func waitUntil(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func testSong(title string) subsonic.Song {
	return subsonic.Song{ID: "id-" + title, Title: title, Artist: "Test Artist", Album: "Test Album", Duration: 200, Track: 1}
}

// noSecrets fails if a secret appears in the logs, the status the window gets, or any file in folder.
func noSecrets(t *testing.T, m *Manager, logs *logBuf, folder string, secrets ...string) {
	t.Helper()
	st, _ := json.Marshal(m.Status())
	var files strings.Builder
	filepath.Walk(folder, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			data, _ := os.ReadFile(p)
			files.Write(data)
		}
		return nil
	})
	for _, s := range secrets {
		for where, text := range map[string]string{"logs": logs.String(), "status": string(st), "files": files.String()} {
			if strings.Contains(text, s) {
				t.Errorf("a secret is in the %s", where)
			}
		}
	}
}

func TestListenBrainzFlow(t *testing.T) {
	fake := newLBFake(t)
	folder := t.TempDir()
	store := &memoryStore{m: map[string][]byte{}}
	m, logs := newManager(t, Options{Store: store, Folder: folder})
	ctx := context.Background()

	if _, err := m.ConnectListenBrainz(ctx, fake.srv.URL, "wrong-token"); err == nil {
		t.Fatal("a wrong token was accepted")
	}
	if _, err := m.ConnectListenBrainz(ctx, "http://example.org", lbToken); err == nil {
		t.Fatal("plain http to another computer was accepted")
	}
	user, err := m.ConnectListenBrainz(ctx, fake.srv.URL+"/", lbToken)
	if err != nil || user != "test-user" {
		t.Fatalf("connect: %q %v", user, err)
	}
	if m.Active() {
		t.Error("active with the switch off")
	}
	m.SetOn(ListenBrainzID, true)
	if !m.Active() {
		t.Fatal("not active")
	}
	st := m.Status().ListenBrainz
	if !st.Connected || st.User != "test-user" || st.Server != fake.srv.URL {
		t.Errorf("status %+v", st)
	}

	m.NowPlaying(testSong("One"))
	m.Listened(testSong("One"), time.Unix(1700000000, 0))
	waitUntil(t, "the listen", 3*time.Second, func() bool { return fake.listens() == 1 })
	var sawNow, sawSingle bool
	for _, s := range fake.submissions() {
		sawNow = sawNow || s.Type == "playing_now"
		if s.Type == "single" {
			sawSingle = true
			if s.Payload[0].ListenedAt != 1700000000 || s.Payload[0].Meta.Track != "One" {
				t.Errorf("listen %+v", s.Payload[0])
			}
		}
	}
	if !sawNow || !sawSingle {
		t.Errorf("now playing %v, single %v", sawNow, sawSingle)
	}
	for _, ua := range fake.userAgents {
		if ua != userAgent {
			t.Errorf("User-Agent %q", ua)
		}
	}

	// offline: kept on disk, then sent in one import once the service answers again
	fake.set(func(f *lbFake) { f.down = true })
	for i := range 5 {
		m.Listened(testSong(fmt.Sprint("Offline ", i)), time.Unix(1700001000+int64(i)*300, 0))
	}
	waitUntil(t, "five waiting", 2*time.Second, func() bool { return m.Status().ListenBrainz.Waiting == 5 })
	if fi, err := os.Stat(filepath.Join(folder, "scrobbles-listenbrainz.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("queue file: %v", err)
	}
	m.NowPlaying(testSong("Not kept")) // never queued
	time.Sleep(300 * time.Millisecond)
	if m.Status().ListenBrainz.Waiting != 5 {
		t.Error("now playing was queued")
	}
	fake.set(func(f *lbFake) { f.down = false })
	m.Poke()
	waitUntil(t, "the flush", 3*time.Second, func() bool { return m.Status().ListenBrainz.Waiting == 0 })
	subs := fake.submissions()
	last := subs[len(subs)-1]
	if last.Type != "import" || len(last.Payload) != 5 || last.Payload[0].Meta.Track != "Offline 0" {
		t.Errorf("flush: %s with %d listens", last.Type, len(last.Payload))
	}
	for _, s := range subs {
		for _, l := range s.Payload {
			if l.Meta.Track == "Not kept" && s.Type != "playing_now" {
				t.Error("now playing sent as a listen")
			}
		}
	}

	// a refused listen in a batch: the others go, it is dropped
	fake.set(func(f *lbFake) { f.down, f.reject = true, "Bad" })
	m.Listened(testSong("Good 1"), time.Unix(1700005000, 0))
	m.Listened(testSong("Bad"), time.Unix(1700005300, 0))
	m.Listened(testSong("Good 2"), time.Unix(1700005600, 0))
	waitUntil(t, "three waiting", 2*time.Second, func() bool { return m.Status().ListenBrainz.Waiting == 3 })
	before := fake.listens()
	fake.set(func(f *lbFake) { f.down = false })
	m.Poke()
	waitUntil(t, "the refused one dropped", 3*time.Second, func() bool { return m.Status().ListenBrainz.Waiting == 0 })
	if got := fake.listens() - before; got != 2 {
		t.Errorf("%d listens arrived, want 2", got)
	}

	noSecrets(t, m, logs, folder, lbToken)

	// kept in the store, read back by the next start
	m.Close()
	m2, _ := newManager(t, Options{Store: store, Folder: folder})
	if st := m2.Status().ListenBrainz; !st.Connected || st.User != "test-user" {
		t.Errorf("after a restart: %+v", st)
	}
	if err := m2.Disconnect(ListenBrainzID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ListenBrainzID); err == nil {
		t.Error("the token is still kept after Disconnect")
	}
}

func TestListenBrainzRateLimit(t *testing.T) {
	fake := newLBFake(t)
	m, _ := newManager(t, Options{MinBackoff: time.Hour, MaxBackoff: time.Hour})
	if _, err := m.ConnectListenBrainz(context.Background(), fake.srv.URL, lbToken); err != nil {
		t.Fatal(err)
	}
	m.SetOn(ListenBrainzID, true)
	fake.set(func(f *lbFake) { f.status, f.statusTimes, f.resetIn = http.StatusTooManyRequests, 1, "1" })
	start := time.Now()
	m.Listened(testSong("Limited"), time.Unix(1700000000, 0))
	m.Poke() // a Poke doesn't cut a rate limit short
	waitUntil(t, "the listen after the limit", 5*time.Second, func() bool { return fake.listens() == 1 })
	if d := time.Since(start); d < 1500*time.Millisecond {
		t.Errorf("sent again after %v; the service asked for 1 s (plus one)", d)
	}
}

func TestListenBrainzInvalidToken(t *testing.T) {
	fake := newLBFake(t)
	m, _ := newManager(t, Options{})
	if _, err := m.ConnectListenBrainz(context.Background(), fake.srv.URL, lbToken); err != nil {
		t.Fatal(err)
	}
	m.SetOn(ListenBrainzID, true)
	fake.set(func(f *lbFake) { f.status, f.statusTimes = http.StatusUnauthorized, 100 })
	m.Listened(testSong("Revoked"), time.Unix(1700000000, 0))
	waitUntil(t, "reconnect", 3*time.Second, func() bool { return m.Status().ListenBrainz.Reconnect })
	if m.Status().ListenBrainz.Waiting != 0 || m.Active() {
		t.Errorf("after the token was refused: %+v", m.Status().ListenBrainz)
	}
}

// --- Last.fm ---

type lfFake struct {
	srv      *httptest.Server
	mu       sync.Mutex
	approved bool
	errCode  int // answer track.scrobble with this error while errTimes > 0
	errTimes int
	down     bool
	calls    map[string]int
	batches  [][]string // titles per track.scrobble call
	nowPlay  []string
	badSig   int
}

func newLFFake(t *testing.T) *lfFake {
	f := &lfFake{calls: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodPost || r.URL.RawQuery != "" {
			t.Errorf("a call by %s with %q in the address", r.Method, r.URL.RawQuery)
		}
		body, _ := io.ReadAll(r.Body)
		p, _ := url.ParseQuery(string(body))
		fail := func(code int) { json.NewEncoder(w).Encode(map[string]any{"error": code, "message": "fake"}) }
		method := p.Get("method")
		f.calls[method]++
		sig := p.Get("api_sig")
		p.Del("api_sig")
		if p.Get("api_key") != lfKey {
			fail(10)
			return
		}
		if sig != sign(p, lfSecret) {
			f.badSig++
			fail(13)
			return
		}
		switch method {
		case "auth.getToken":
			json.NewEncoder(w).Encode(map[string]any{"token": "fake-auth-token"})
		case "auth.getSession":
			if p.Get("token") != "fake-auth-token" {
				fail(4)
			} else if !f.approved {
				fail(14)
			} else {
				json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"name": "test-user", "key": lfSession, "subscriber": 0}})
			}
		case "track.updateNowPlaying", "track.scrobble":
			if p.Get("sk") != lfSession {
				fail(9)
				return
			}
			if method == "track.updateNowPlaying" {
				f.nowPlay = append(f.nowPlay, p.Get("track"))
				json.NewEncoder(w).Encode(map[string]any{"nowplaying": map[string]any{}})
				return
			}
			if f.errTimes > 0 {
				f.errTimes--
				fail(f.errCode)
				return
			}
			var titles []string
			for i := 0; p.Has(fmt.Sprintf("track[%d]", i)); i++ {
				if p.Get(fmt.Sprintf("timestamp[%d]", i)) == "" {
					fail(6)
					return
				}
				titles = append(titles, p.Get(fmt.Sprintf("track[%d]", i)))
			}
			if len(titles) > 50 {
				fail(6)
				return
			}
			f.batches = append(f.batches, titles)
			json.NewEncoder(w).Encode(map[string]any{"scrobbles": map[string]any{"@attr": map[string]any{"accepted": len(titles), "ignored": 0}}})
		default:
			fail(3)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *lfFake) scrobbled() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range f.batches {
		n += len(b)
	}
	return n
}

func (f *lfFake) set(fn func(f *lfFake)) {
	f.mu.Lock()
	fn(f)
	f.mu.Unlock()
}

func connectLastfm(t *testing.T, m *Manager, fake *lfFake) {
	t.Helper()
	ctx := context.Background()
	page, err := m.StartLastfm(ctx, lfKey, lfSecret)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(page)
	if !strings.HasPrefix(page, LastfmAuthPage+"?") || u.Query().Get("api_key") != lfKey || u.Query().Get("token") != "fake-auth-token" {
		t.Errorf("approval page %q", page)
	}
	if _, err := m.FinishLastfm(ctx); err == nil || !strings.Contains(err.Error(), "Approve") {
		t.Errorf("finish before approving: %v", err)
	}
	fake.set(func(f *lfFake) { f.approved = true })
	name, err := m.FinishLastfm(ctx)
	if err != nil || name != "test-user" {
		t.Fatalf("finish: %q %v", name, err)
	}
}

func TestLastfmFlow(t *testing.T) {
	fake := newLFFake(t)
	folder := t.TempDir()
	store := &memoryStore{m: map[string][]byte{}}
	m, logs := newManager(t, Options{Store: store, Folder: folder, LastfmRoot: fake.srv.URL})
	if _, err := m.StartLastfm(context.Background(), "wrong-key", lfSecret); err == nil {
		t.Error("a wrong key was accepted")
	}
	connectLastfm(t, m, fake)
	m.SetOn(LastfmID, true)
	if st := m.Status().Lastfm; !st.Connected || st.User != "test-user" || st.Reconnect {
		t.Errorf("status %+v", st)
	}

	m.NowPlaying(testSong("One"))
	m.Listened(testSong("One"), time.Unix(1700000000, 0))
	waitUntil(t, "the scrobble", 3*time.Second, func() bool { return fake.scrobbled() == 1 })
	waitUntil(t, "now playing", 2*time.Second, func() bool { fake.mu.Lock(); defer fake.mu.Unlock(); return len(fake.nowPlay) == 1 })

	// offline, then 120 listens go in batches of at most 50
	fake.set(func(f *lfFake) { f.down = true })
	for i := range 120 {
		m.Listened(testSong(fmt.Sprint("Batch ", i)), time.Unix(1700001000+int64(i)*200, 0))
	}
	waitUntil(t, "120 waiting", 3*time.Second, func() bool { return m.Status().Lastfm.Waiting == 120 })
	fake.set(func(f *lfFake) { f.down = false })
	m.Poke()
	waitUntil(t, "the flush", 5*time.Second, func() bool { return m.Status().Lastfm.Waiting == 0 })
	fake.mu.Lock()
	sizes := []int{}
	for _, b := range fake.batches[1:] {
		sizes = append(sizes, len(b))
	}
	first := fake.batches[1][0]
	bad := fake.badSig
	fake.mu.Unlock()
	if fmt.Sprint(sizes) != "[50 50 20]" || first != "Batch 0" {
		t.Errorf("batches %v, first %q", sizes, first)
	}
	if bad != 0 {
		t.Errorf("%d calls with a wrong signature", bad)
	}

	// 11, 16 and 29 are tried again; a refusal (6) is dropped
	for _, code := range []int{11, 16, 29} {
		fake.set(func(f *lfFake) { f.errCode, f.errTimes = code, 1 })
		before := fake.scrobbled()
		m.Listened(testSong(fmt.Sprint("Retry ", code)), time.Unix(1700100000, 0))
		if code == 29 { // the Manager waits 5 minutes, and a Poke doesn't cut a rate limit short
			waitUntil(t, "the rate limit", 2*time.Second, func() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.svcs[LastfmID].held })
			m.mu.Lock()
			s := m.svcs[LastfmID]
			if time.Until(s.retryAt) < 4*time.Minute {
				t.Errorf("error 29: held %v, retry in %v", s.held, time.Until(s.retryAt))
			}
			s.retryAt, s.held = time.Time{}, false // the test doesn't wait five minutes
			m.mu.Unlock()
			m.Poke()
		}
		waitUntil(t, fmt.Sprint("the retry after ", code), 3*time.Second, func() bool { return fake.scrobbled() == before+1 })
	}
	fake.set(func(f *lfFake) { f.errCode, f.errTimes = 6, 1 })
	before := fake.scrobbled()
	m.Listened(testSong("Refused"), time.Unix(1700200000, 0))
	waitUntil(t, "the refused one dropped", 3*time.Second, func() bool { return m.Status().Lastfm.Waiting == 0 })
	time.Sleep(300 * time.Millisecond)
	if fake.scrobbled() != before {
		t.Error("a refused listen was sent again")
	}

	noSecrets(t, m, logs, folder, lfSecret, lfSession)
	data, _ := store.Get(LastfmID)
	if !strings.Contains(string(data), lfSession) || !strings.Contains(string(data), lfSecret) {
		t.Error("the session and secret aren't in the store")
	}
}

func TestLastfmInvalidSession(t *testing.T) {
	fake := newLFFake(t)
	m, logs := newManager(t, Options{LastfmRoot: fake.srv.URL})
	connectLastfm(t, m, fake)
	m.SetOn(LastfmID, true)
	fake.set(func(f *lfFake) { f.errCode, f.errTimes = 9, 1 })
	m.Listened(testSong("Session gone"), time.Unix(1700000000, 0))
	waitUntil(t, "reconnect", 3*time.Second, func() bool { return m.Status().Lastfm.Reconnect })
	if m.Status().Lastfm.Waiting != 0 || m.Active() {
		t.Errorf("after error 9: %+v", m.Status().Lastfm)
	}
	if !strings.Contains(logs.String(), "connect again") {
		t.Error("error 9 wasn't reported")
	}
	// connecting again clears it
	fake.set(func(f *lfFake) { f.approved = false })
	connectLastfm(t, m, fake)
	if m.Status().Lastfm.Reconnect || !m.Active() {
		t.Errorf("after connecting again: %+v", m.Status().Lastfm)
	}
}

// The queue survives a restart, and the next start sends it.
func TestQueueSurvivesRestart(t *testing.T) {
	fake := newLBFake(t)
	folder := t.TempDir()
	store := &memoryStore{m: map[string][]byte{}}
	m, _ := newManager(t, Options{Store: store, Folder: folder})
	if _, err := m.ConnectListenBrainz(context.Background(), fake.srv.URL, lbToken); err != nil {
		t.Fatal(err)
	}
	m.SetOn(ListenBrainzID, true)
	fake.set(func(f *lbFake) { f.down = true })
	m.Listened(testSong("Kept"), time.Unix(1700000000, 0))
	waitUntil(t, "one waiting", 2*time.Second, func() bool { return m.Status().ListenBrainz.Waiting == 1 })
	m.Close()
	fake.set(func(f *lbFake) { f.down = false })
	m2, _ := newManager(t, Options{Store: store, Folder: folder})
	if m2.Status().ListenBrainz.Waiting != 1 {
		t.Fatal("the queue wasn't read back")
	}
	m2.SetOn(ListenBrainzID, true)
	waitUntil(t, "sent after the restart", 3*time.Second, func() bool { return fake.listens() == 1 })
}

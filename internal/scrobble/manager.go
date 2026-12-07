package scrobble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"goobmusic/internal/subsonic"
)

// Service ids: the keychain accounts, the queue files' names and the keys of Status.
const (
	ListenBrainzID = "listenbrainz"
	LastfmID       = "lastfm"
)

// Store keeps the logins (the system keychain; core.Keychain has the same methods).
type Store interface {
	Set(account string, data []byte) error
	Get(account string) ([]byte, error)
	Delete(account string) error
}

// Options set up the Manager.
type Options struct {
	Store  Store  // nil: kept in memory only (development builds)
	Folder string // where the queues are kept (the app's settings folder); "" in memory only
	Logf   func(format string, args ...any)
	// OnChange is called (on a goroutine of its own) when Status changed.
	OnChange func()
	// LastfmRoot is Last.fm's API address (tests: a local fake); "" LastfmRoot.
	LastfmRoot string
	// MinBackoff and MaxBackoff bound the wait before sending again after a failure (default 30 s and 30 min).
	MinBackoff, MaxBackoff time.Duration
	// Cap is how many listens wait per service (default QueueCap).
	Cap int
}

// ServiceStatus is what the window shows about one service. It holds no secret.
type ServiceStatus struct {
	On        bool   `json:"on"`        // the user's switch
	Connected bool   `json:"connected"` // a login is kept
	User      string `json:"user"`
	Server    string `json:"server"`    // ListenBrainz: a custom address ("" the default)
	Reconnect bool   `json:"reconnect"` // the service stopped accepting the login: connect again
	Waiting   int    `json:"waiting"`   // listens not delivered yet
}

// Status is both services.
type Status struct {
	ListenBrainz ServiceStatus `json:"listenBrainz"`
	Lastfm       ServiceStatus `json:"lastfm"`
}

// login is what the keychain item holds.
type login struct {
	Server  string `json:"server,omitempty"`  // ListenBrainz: custom address
	Token   string `json:"token,omitempty"`   // ListenBrainz: user token
	Key     string `json:"key,omitempty"`     // Last.fm: API key
	Secret  string `json:"secret,omitempty"`  // Last.fm: shared secret
	Session string `json:"session,omitempty"` // Last.fm: session key
	User    string `json:"user"`
}

type service struct {
	id, name  string
	on        bool
	client    Service // nil: not connected
	user      string
	server    string
	reconnect bool
	q         *Queue
	wake      chan struct{}
	retryAt   time.Time // no sending before then (after a failure)
	held      bool      // retryAt was asked for by the service (a rate limit): a Poke doesn't cut it short
	failures  int
	sending   sync.Mutex // one flush at a time
}

// Manager sends plays to the connected services. Its methods are safe from any goroutine.
type Manager struct {
	opts Options

	mu      sync.Mutex
	svcs    map[string]*service
	pending *lastfmPending // a Last.fm sign-in waiting for the user's approval
	quit    chan struct{}
	wg      sync.WaitGroup
	closed  bool
	changes chan struct{}
}

type lastfmPending struct {
	key, secret, token string
}

// New reads the kept logins and starts a sender per service; the switches start off (SetOn).
func New(o Options) *Manager {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.Store == nil {
		o.Store = &memoryStore{m: map[string][]byte{}}
	}
	if o.LastfmRoot == "" {
		o.LastfmRoot = LastfmRoot
	}
	if o.MinBackoff == 0 {
		o.MinBackoff = 30 * time.Second
	}
	if o.MaxBackoff == 0 {
		o.MaxBackoff = 30 * time.Minute
	}
	if o.Cap == 0 {
		o.Cap = QueueCap
	}
	m := &Manager{opts: o, svcs: map[string]*service{}, quit: make(chan struct{}), changes: make(chan struct{}, 1)}
	for _, s := range []*service{{id: ListenBrainzID, name: "ListenBrainz"}, {id: LastfmID, name: "Last.fm"}} {
		path := ""
		if o.Folder != "" {
			path = filepath.Join(o.Folder, "scrobbles-"+s.id+".json")
		}
		s.q = OpenQueue(path, o.Cap)
		s.wake = make(chan struct{}, 1)
		if data, err := o.Store.Get(s.id); err == nil {
			var l login
			if json.Unmarshal(data, &l) == nil {
				s.client, s.user, s.server = m.clientFor(s.id, l), l.User, l.Server
			}
		}
		m.svcs[s.id] = s
		m.wg.Add(1)
		go m.sender(s)
	}
	m.wg.Add(1)
	go m.notifier()
	return m
}

// clientFor makes the client for a kept login (nil if it is incomplete).
func (m *Manager) clientFor(id string, l login) Service {
	switch id {
	case ListenBrainzID:
		root, err := CheckRoot(l.Server)
		if err != nil || l.Token == "" {
			return nil
		}
		return NewListenBrainz(root, l.Token)
	case LastfmID:
		if l.Key == "" || l.Secret == "" || l.Session == "" {
			return nil
		}
		return NewLastfm(m.opts.LastfmRoot, l.Key, l.Secret, l.Session)
	}
	return nil
}

// Close stops the senders (an unfinished call is abandoned; its listens stay queued).
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.quit)
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *Manager) changed() {
	select {
	case m.changes <- struct{}{}:
	default:
	}
}

func (m *Manager) notifier() {
	defer m.wg.Done()
	for {
		select {
		case <-m.quit:
			return
		case <-m.changes:
			if m.opts.OnChange != nil {
				m.opts.OnChange()
			}
		}
	}
}

func (s *service) active() bool { return s.on && s.client != nil && !s.reconnect }

func (s *service) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// SetOn is the user's switch for a service.
func (m *Manager) SetOn(id string, on bool) {
	m.mu.Lock()
	s := m.svcs[id]
	if s == nil || s.on == on {
		m.mu.Unlock()
		return
	}
	s.on = on
	m.mu.Unlock()
	s.kick()
	m.changed()
}

// Status is what the window shows.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := func(s *service) ServiceStatus {
		return ServiceStatus{On: s.on, Connected: s.client != nil, User: s.user, Server: s.server, Reconnect: s.reconnect,
			Waiting: s.q.Len()}
	}
	return Status{ListenBrainz: st(m.svcs[ListenBrainzID]), Lastfm: st(m.svcs[LastfmID])}
}

// Active: some service is switched on and connected (the core counts plays for it).
func (m *Manager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.svcs {
		if s.active() {
			return true
		}
	}
	return false
}

// NowPlaying tells each active service what has just started. Failures are not retried.
func (m *Manager) NowPlaying(song subsonic.Song) {
	t := TrackOf(song)
	if t.Artist == "" || t.Title == "" {
		return
	}
	m.mu.Lock()
	var to []*service
	var clients []Service
	for _, s := range m.svcs {
		if s.active() {
			to, clients = append(to, s), append(clients, s.client)
		}
	}
	m.mu.Unlock()
	for i, s := range to {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := clients[i].NowPlaying(ctx, t); err != nil {
				e := errorOf(err)
				if e.Kind == Unauthorized {
					m.needReconnect(s, e)
				}
			}
		}()
	}
}

// Listened queues a counted play for each active service and wakes its sender.
func (m *Manager) Listened(song subsonic.Song, started time.Time) {
	t := TrackOf(song)
	if t.Artist == "" || t.Title == "" {
		return
	}
	l := Listen{Track: t, At: started.Unix()}
	m.mu.Lock()
	var to []*service
	for _, s := range m.svcs {
		if s.active() {
			to = append(to, s)
		}
	}
	m.mu.Unlock()
	for _, s := range to {
		dropped, err := s.q.Add(l)
		if err != nil {
			m.opts.Logf("scrobble: %s: couldn't keep the queue: %v", s.name, err)
		}
		if dropped > 0 {
			m.opts.Logf("scrobble: %s: queue full, %d oldest listens dropped", s.name, dropped)
		}
		s.kick()
	}
	if len(to) > 0 {
		m.changed()
	}
}

// Poke tries again now whatever waits after a failure (the network came back), except where a service asked for
// a pause (rate limit).
func (m *Manager) Poke() {
	m.mu.Lock()
	for _, s := range m.svcs {
		if !s.held {
			s.retryAt = time.Time{}
		}
	}
	svcs := []*service{m.svcs[ListenBrainzID], m.svcs[LastfmID]}
	m.mu.Unlock()
	for _, s := range svcs {
		s.kick()
	}
}

func (m *Manager) needReconnect(s *service, e *Error) {
	m.mu.Lock()
	was := s.reconnect
	s.reconnect = s.client != nil
	m.mu.Unlock()
	if !was {
		m.opts.Logf("scrobble: %s no longer accepts the login (%s): connect again in Settings", s.name, e.Msg)
		m.changed()
	}
}

// sender sends a service's queue whenever woken, and again after a failure once its wait is over.
func (m *Manager) sender(s *service) {
	defer m.wg.Done()
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	s.kick() // whatever was left from the last run
	for {
		select {
		case <-m.quit:
			return
		case <-s.wake:
		case <-timer.C:
		}
		if wait := m.flush(s); wait > 0 {
			timer.Reset(wait)
		}
	}
}

// flush sends the queue in batches while the service takes them. It returns how long to wait before trying
// again (0: nothing to retry).
func (m *Manager) flush(s *service) time.Duration {
	s.sending.Lock()
	defer s.sending.Unlock()
	for {
		m.mu.Lock()
		client, active, wait := s.client, s.active(), time.Until(s.retryAt)
		m.mu.Unlock()
		if !active || s.q.Len() == 0 {
			return 0
		}
		if wait > 0 {
			return wait
		}
		batch := s.q.Peek(client.MaxBatch())
		err := m.submit(client, batch)
		if err == nil {
			s.q.Remove(batch)
			m.mu.Lock()
			s.failures, s.held = 0, false
			m.mu.Unlock()
			m.changed()
			continue
		}
		e := errorOf(err)
		switch e.Kind {
		case Rejected:
			if len(batch) == 1 {
				m.opts.Logf("scrobble: %s refused a listen (%s); dropped", s.name, e.Msg)
				s.q.Remove(batch)
				m.changed()
				continue
			}
			// one listen may spoil a batch: send them one at a time and drop only the ones refused
			if w := m.sendOneByOne(s, client, batch); w > 0 {
				return w
			}
			continue
		case Unauthorized:
			s.q.Remove(batch)
			m.opts.Logf("scrobble: %s: %d listens dropped", s.name, len(batch))
			m.needReconnect(s, e)
			return 0
		default:
			return m.backoff(s, e)
		}
	}
}

func (m *Manager) submit(client Service, batch []Listen) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return client.Submit(ctx, batch)
}

func (m *Manager) sendOneByOne(s *service, client Service, batch []Listen) time.Duration {
	for _, l := range batch {
		err := m.submit(client, []Listen{l})
		if err == nil {
			s.q.Remove([]Listen{l})
			continue
		}
		e := errorOf(err)
		switch e.Kind {
		case Rejected:
			m.opts.Logf("scrobble: %s refused a listen (%s); dropped", s.name, e.Msg)
			s.q.Remove([]Listen{l})
		case Unauthorized:
			s.q.Remove([]Listen{l})
			m.needReconnect(s, e)
			m.changed()
			return 0
		default:
			m.changed()
			return m.backoff(s, e)
		}
	}
	m.changed()
	return 0
}

// backoff sets the wait after a failure worth retrying: what the service asked for, else 30 s doubling up to
// 30 minutes.
func (m *Manager) backoff(s *service, e *Error) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	wait := e.After
	s.held = wait > 0
	if wait == 0 {
		wait = m.opts.MinBackoff << min(s.failures, 10)
		wait = min(wait, m.opts.MaxBackoff)
	}
	s.failures++
	s.retryAt = time.Now().Add(wait)
	if s.failures == 1 {
		m.opts.Logf("scrobble: %s: couldn't send (%s); trying again in %v", s.name, e.Msg, wait.Round(time.Second))
	}
	return wait
}

// --- connecting ---

// errUnreachable and the other texts here are shown in the window as they are.
func unreachable(name string) error {
	return fmt.Errorf("Couldn't reach %s. Try again.", name)
}

// ConnectListenBrainz checks a user token (and, if given, the address of a ListenBrainz-compatible server) and
// keeps it. It returns the account's name.
func (m *Manager) ConnectListenBrainz(ctx context.Context, server, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 256 || strings.ContainsAny(token, " \t\r\n") {
		return "", errors.New("Paste the user token from your ListenBrainz settings.")
	}
	root, err := CheckRoot(server)
	if err != nil {
		return "", err
	}
	c := NewListenBrainz(root, token)
	user, err := c.Validate(ctx)
	if err != nil {
		if errorOf(err).Kind == Unauthorized {
			return "", errors.New("ListenBrainz didn't accept this token.")
		}
		return "", unreachable("ListenBrainz")
	}
	custom := ""
	if root != ListenBrainzRoot {
		custom = root
	}
	return user, m.keep(ListenBrainzID, login{Server: custom, Token: token, User: user}, c)
}

// StartLastfm begins connecting Last.fm with the user's own API key and secret: it asks Last.fm for a token and
// returns the page where the user approves GoobMusic. FinishLastfm completes it.
func (m *Manager) StartLastfm(ctx context.Context, key, secret string) (string, error) {
	key, secret = strings.TrimSpace(key), strings.TrimSpace(secret)
	if !plausibleKey(key) || !plausibleKey(secret) {
		return "", errors.New("Enter the API key and shared secret of your Last.fm API account.")
	}
	c := NewLastfm(m.opts.LastfmRoot, key, secret, "")
	token, err := c.GetToken(ctx)
	if err != nil {
		if errorOf(err).Kind == Unauthorized {
			return "", errors.New("Last.fm didn't accept this API key.")
		}
		return "", unreachable("Last.fm")
	}
	m.mu.Lock()
	m.pending = &lastfmPending{key: key, secret: secret, token: token}
	m.mu.Unlock()
	return c.AuthURL(token), nil
}

func plausibleKey(s string) bool {
	return s != "" && len(s) <= 128 && !strings.ContainsAny(s, " \t\r\n&?=/")
}

// FinishLastfm completes connecting once the user approved GoobMusic in the browser; it returns the account's name.
func (m *Manager) FinishLastfm(ctx context.Context) (string, error) {
	m.mu.Lock()
	p := m.pending
	m.mu.Unlock()
	if p == nil {
		return "", errors.New("Start again with Connect.")
	}
	c := NewLastfm(m.opts.LastfmRoot, p.key, p.secret, "")
	name, sk, err := c.GetSession(ctx, p.token)
	switch {
	case errors.Is(err, ErrNotApproved):
		return "", errors.New("Approve GoobMusic on the Last.fm page first, then press Finish.")
	case err != nil && errorOf(err).Kind == Unauthorized:
		m.CancelLastfm()
		return "", errors.New("Last.fm didn't accept this sign-in. Start again with Connect.")
	case err != nil:
		return "", unreachable("Last.fm")
	}
	m.CancelLastfm()
	return name, m.keep(LastfmID, login{Key: p.key, Secret: p.secret, Session: sk, User: name},
		NewLastfm(m.opts.LastfmRoot, p.key, p.secret, sk))
}

// CancelLastfm forgets a Last.fm sign-in that wasn't finished.
func (m *Manager) CancelLastfm() {
	m.mu.Lock()
	m.pending = nil
	m.mu.Unlock()
}

// keep stores a login and uses it. Listens still waiting from an earlier login of the same service stay, unless
// it was another account.
func (m *Manager) keep(id string, l login, c Service) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := m.opts.Store.Set(id, data); err != nil {
		return errors.New("Couldn't keep the login in the keychain.")
	}
	m.mu.Lock()
	s := m.svcs[id]
	if s.user != l.User || s.server != l.Server {
		s.q.Clear()
	}
	s.client, s.user, s.server, s.reconnect = c, l.User, l.Server, false
	s.retryAt, s.held, s.failures = time.Time{}, false, 0
	m.mu.Unlock()
	s.kick()
	m.changed()
	return nil
}

// Disconnect forgets a service's login and the listens still waiting for it.
func (m *Manager) Disconnect(id string) error {
	m.mu.Lock()
	s := m.svcs[id]
	if s == nil {
		m.mu.Unlock()
		return errors.New("unknown service")
	}
	s.client, s.user, s.server, s.reconnect = nil, "", "", false
	s.q.Clear()
	m.mu.Unlock()
	m.changed()
	if err := m.opts.Store.Delete(id); err != nil {
		return errors.New("Couldn't remove the login from the keychain.")
	}
	return nil
}

// memoryStore keeps logins while the app runs (development builds, tests).
type memoryStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (s *memoryStore) Set(a string, d []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[a] = append([]byte(nil), d...)
	return nil
}

func (s *memoryStore) Get(a string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.m[a]
	if !ok {
		return nil, errors.New("nothing stored")
	}
	return d, nil
}

func (s *memoryStore) Delete(a string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, a)
	return nil
}

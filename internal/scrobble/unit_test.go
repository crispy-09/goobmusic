package scrobble

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSign(t *testing.T) {
	p := url.Values{"method": {"auth.getSession"}, "api_key": {"k3y"}, "token": {"t0k"}, "format": {"json"}}
	sum := md5.Sum([]byte("api_keyk3ymethodauth.getSessiontokent0ks3cret"))
	if got, want := sign(p, "s3cret"), hex.EncodeToString(sum[:]); got != want {
		t.Errorf("sign = %s, want %s", got, want)
	}
	// non-ASCII values are signed as UTF-8 bytes, and order of insertion doesn't matter
	a := url.Values{}
	a.Set("track[0]", "第一信号")
	a.Set("artist[0]", "Ä")
	b := url.Values{}
	b.Set("artist[0]", "Ä")
	b.Set("track[0]", "第一信号")
	if sign(a, "x") != sign(b, "x") {
		t.Error("the signature depends on the order the parameters were set in")
	}
	sum = md5.Sum([]byte("artist[0]Ätrack[0]第一信号x"))
	if sign(a, "x") != hex.EncodeToString(sum[:]) {
		t.Error("UTF-8 values signed wrongly")
	}
}

var song = Track{Artist: "Test Artist", Title: "Test Song", Album: "Test Album", AlbumArtist: "Various", Duration: 201.6, TrackNumber: 3}

func TestListenBrainzPayload(t *testing.T) {
	data, _ := json.Marshal(lbPayload("single", []Listen{{Track: song, At: 1700000000}}))
	var got map[string]any
	json.Unmarshal(data, &got)
	if got["listen_type"] != "single" {
		t.Errorf("type %v", got["listen_type"])
	}
	l := got["payload"].([]any)[0].(map[string]any)
	if l["listened_at"].(float64) != 1700000000 {
		t.Errorf("listened_at %v", l["listened_at"])
	}
	m := l["track_metadata"].(map[string]any)
	if m["artist_name"] != "Test Artist" || m["track_name"] != "Test Song" || m["release_name"] != "Test Album" {
		t.Errorf("metadata %v", m)
	}
	info := m["additional_info"].(map[string]any)
	if info["submission_client"] != ClientName || info["submission_client_version"] != ClientVersion ||
		info["duration_ms"].(float64) != 201600 || info["tracknumber"].(float64) != 3 {
		t.Errorf("additional_info %v", info)
	}
	data, _ = json.Marshal(lbPayload("playing_now", []Listen{{Track: song, At: 1700000000}}))
	if strings.Contains(string(data), "listened_at") || !strings.Contains(string(data), `"playing_now"`) {
		t.Errorf("playing_now: %s", data)
	}
}

func TestLastfmParams(t *testing.T) {
	p := scrobbleParams([]Listen{{Track: song, At: 1700000000}, {Track: Track{Artist: "A", Title: "B"}, At: 1700000300}})
	want := map[string]string{"artist[0]": "Test Artist", "track[0]": "Test Song", "album[0]": "Test Album",
		"albumArtist[0]": "Various", "duration[0]": "202", "trackNumber[0]": "3", "timestamp[0]": "1700000000",
		"artist[1]": "A", "track[1]": "B", "timestamp[1]": "1700000300"}
	for k, v := range want {
		if p.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, p.Get(k), v)
		}
	}
	if p.Has("album[1]") || p.Has("duration[1]") {
		t.Error("empty fields sent")
	}
	np := nowPlayingParams(song)
	if np.Get("artist") != "Test Artist" || np.Get("track") != "Test Song" || np.Has("timestamp") {
		t.Errorf("now playing %v", np)
	}
}

func TestCheckRoot(t *testing.T) {
	ok := map[string]string{"": ListenBrainzRoot, "https://lb.example.org/": "https://lb.example.org",
		"http://127.0.0.1:8100": "http://127.0.0.1:8100", "http://localhost:1/x/": "http://localhost:1/x", "http://[::1]:9": "http://[::1]:9"}
	for in, want := range ok {
		if got, err := CheckRoot(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"http://lb.example.org", "ftp://x", "https://u:p@x.org", "https://x.org/?a=1", "x.org", "https://x.org/#f"} {
		if _, err := CheckRoot(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestLastfmErrorClasses(t *testing.T) {
	for code, kind := range map[int]Kind{11: Retry, 16: Retry, 29: Retry, 9: Unauthorized, 10: Unauthorized, 26: Unauthorized, 6: Rejected, 7: Rejected} {
		if e := lastfmError(code, ""); e.Kind != kind {
			t.Errorf("error %d: kind %v, want %v", code, e.Kind, kind)
		}
	}
	if lastfmError(29, "").After == 0 {
		t.Error("a rate limit should wait")
	}
}

func TestQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "q.json")
	q := OpenQueue(path, 3)
	for i := range 5 {
		dropped, err := q.Add(Listen{Track: Track{Artist: "a", Title: "t"}, At: int64(i)})
		if err != nil {
			t.Fatal(err)
		}
		if want := max(0, i-2); (dropped > 0) != (want > 0) {
			t.Errorf("add %d dropped %d", i, dropped)
		}
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode: %v %v", fi, err)
	}
	q2 := OpenQueue(path, 3)
	got := q2.Peek(10)
	if len(got) != 3 || got[0].At != 2 || got[2].At != 4 {
		t.Fatalf("after reopening: %+v", got)
	}
	// a batch being sent while the cap drops its oldest: removing it takes only what was sent
	batch := q2.Peek(2)   // 2, 3
	q2.Add(Listen{At: 5}) // drops 2
	q2.Add(Listen{At: 6}) // drops 3
	q2.Remove(batch)
	if got := q2.Peek(10); len(got) != 3 || got[0].At != 4 || got[2].At != 6 {
		t.Errorf("after a removal racing the cap: %+v", got)
	}
	q2.Remove(q2.Peek(10))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("an empty queue keeps its file")
	}
	os.WriteFile(path, []byte("{damaged"), 0o600)
	if OpenQueue(path, 3).Len() != 0 {
		t.Error("a damaged file isn't an empty queue")
	}
}

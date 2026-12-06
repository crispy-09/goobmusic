package mocksubsonic

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var (
	testSrv  *Server
	testHTTP *httptest.Server
	testDir  string
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "mocksubsonic-test-")
	if err != nil {
		panic(err)
	}
	testDir = dir
	testSrv, err = New(dir)
	if err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	testHTTP = httptest.NewServer(testSrv.Handler())
	code := m.Run()
	testHTTP.Close()
	os.RemoveAll(dir)
	os.Exit(code)
}

func authParams() url.Values {
	salt := "abc123"
	sum := md5.Sum([]byte(Password + salt))
	return url.Values{"u": {User}, "t": {hex.EncodeToString(sum[:])}, "s": {salt}, "v": {"1.16.1"}, "c": {"test"}, "f": {"json"}}
}

type resp = map[string]any

func callRaw(t *testing.T, endpoint string, q url.Values) resp {
	t.Helper()
	res, err := http.Get(testHTTP.URL + "/rest/" + endpoint + "?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]resp
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("%s: bad JSON: %v", endpoint, err)
	}
	r := out["subsonic-response"]
	if r == nil {
		t.Fatalf("%s: no subsonic-response", endpoint)
	}
	for k, want := range map[string]any{"version": "1.16.1", "type": "goobmock", "serverVersion": "0.1.0", "openSubsonic": true} {
		if r[k] != want {
			t.Errorf("%s: %s = %v, want %v", endpoint, k, r[k], want)
		}
	}
	return r
}

// call makes an authenticated call; extra key/value pairs are added.
func call(t *testing.T, endpoint string, kv ...string) resp {
	t.Helper()
	q := authParams()
	for i := 0; i+1 < len(kv); i += 2 {
		q.Add(kv[i], kv[i+1])
	}
	return callRaw(t, endpoint, q)
}

func ok(t *testing.T, endpoint string, kv ...string) resp {
	t.Helper()
	r := call(t, endpoint, kv...)
	if r["status"] != "ok" {
		t.Fatalf("%s %v: status %v, error %v", endpoint, kv, r["status"], r["error"])
	}
	return r
}

func errCode(t *testing.T, r resp) int {
	t.Helper()
	if r["status"] != "failed" {
		t.Fatalf("expected failure, got %v", r)
	}
	return int(r["error"].(map[string]any)["code"].(float64))
}

func obj(v any) resp   { return v.(map[string]any) }
func arr(v any) []any  { return v.([]any) }
func num(v any) int    { return int(v.(float64)) }
func str(v any) string { return v.(string) }
func objs(v any) []resp {
	var out []resp
	for _, x := range arr(v) {
		out = append(out, obj(x))
	}
	return out
}

func TestAuth(t *testing.T) {
	base := url.Values{"u": {User}, "v": {"1.16.1"}, "c": {"test"}, "f": {"json"}}
	with := func(kv ...string) url.Values {
		q := url.Values{}
		for k, v := range base {
			q[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		return q
	}
	if r := callRaw(t, "ping", authParams()); r["status"] != "ok" {
		t.Errorf("token auth failed: %v", r)
	}
	if r := callRaw(t, "ping.view", with("p", Password)); r["status"] != "ok" {
		t.Errorf("plain auth failed: %v", r)
	}
	if r := callRaw(t, "ping", with("p", "enc:"+hex.EncodeToString([]byte(Password)))); r["status"] != "ok" {
		t.Errorf("enc: auth failed: %v", r)
	}
	if c := errCode(t, callRaw(t, "ping", with("p", "nope"))); c != 40 {
		t.Errorf("wrong password: code %d", c)
	}
	sum := md5.Sum([]byte("nope" + "salt"))
	if c := errCode(t, callRaw(t, "ping", with("t", hex.EncodeToString(sum[:]), "s", "salt"))); c != 40 {
		t.Errorf("wrong token: code %d", c)
	}
	if c := errCode(t, callRaw(t, "ping", with("p", Password, "u", "someone"))); c != 40 {
		t.Errorf("wrong user: code %d", c)
	}
	if c := errCode(t, callRaw(t, "ping", with())); c != 10 {
		t.Errorf("no credentials: code %d", c)
	}
	for _, k := range []string{"u", "v", "c"} {
		q := with("p", Password)
		q.Del(k)
		if c := errCode(t, callRaw(t, "ping", q)); c != 10 {
			t.Errorf("missing %s: code %d", k, c)
		}
	}
	// POST with a form body.
	res, err := http.PostForm(testHTTP.URL+"/rest/ping.view", with("p", Password))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), `"status":"ok"`) {
		t.Errorf("POST ping: %s", b)
	}
}

func TestSimpleEndpoints(t *testing.T) {
	ok(t, "ping")
	if l := obj(ok(t, "getLicense")["license"]); l["valid"] != true {
		t.Errorf("license: %v", l)
	}
	ext := objs(ok(t, "getOpenSubsonicExtensions")["openSubsonicExtensions"])
	if len(ext) != 1 || ext[0]["name"] != "songLyrics" || len(arr(ext[0]["versions"])) != 2 {
		t.Errorf("extensions: %v", ext)
	}
	if c := errCode(t, call(t, "getAlbum")); c != 10 {
		t.Errorf("getAlbum without id: %d", c)
	}
	for _, ep := range []string{"getAlbum", "getSong", "getArtist", "getPlaylist", "stream", "getCoverArt", "getLyricsBySongId"} {
		if c := errCode(t, call(t, ep, "id", "nope-1")); c != 70 {
			t.Errorf("%s unknown id: %d", ep, c)
		}
	}
}

func TestArtists(t *testing.T) {
	a := obj(ok(t, "getArtists")["artists"])
	if a["ignoredArticles"] == "" {
		t.Error("no ignoredArticles")
	}
	letters := map[string][]string{}
	total := 0
	for _, idx := range objs(a["index"]) {
		for _, ar := range objs(idx["artist"]) {
			letters[str(idx["name"])] = append(letters[str(idx["name"])], str(ar["name"]))
			total++
			if ar["id"] == nil || ar["albumCount"] == nil || ar["coverArt"] == nil {
				t.Errorf("artist fields: %v", ar)
			}
		}
	}
	if total != 6 {
		t.Errorf("got %d artists", total)
	}
	if !contains(letters["F"], "The Fixtures") || !contains(letters["#"], "東京サンプル") || !contains(letters["Q"], "Q. Example") {
		t.Errorf("index: %v", letters)
	}

	ar := obj(ok(t, "getArtist", "id", "ar-2")["artist"])
	if ar["name"] != "Instrumental Unit" || num(ar["albumCount"]) != 3 || len(arr(ar["album"])) != 3 || ar["starred"] == nil {
		t.Errorf("getArtist ar-2: %v", ar)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestAlbumAndSong(t *testing.T) {
	al := obj(ok(t, "getAlbum", "id", "al-1")["album"])
	for _, k := range []string{"id", "name", "artist", "artistId", "coverArt", "songCount", "duration", "year", "created", "starred", "musicBrainzId"} {
		if al[k] == nil {
			t.Errorf("album lacks %s", k)
		}
	}
	songs := objs(al["song"])
	if al["name"] != "Sample Data" || len(songs) != 4 || num(al["year"]) != 2019 {
		t.Errorf("album: %v", al)
	}
	if num(al["duration"]) != 26+29+24+22 {
		t.Errorf("album duration %v", al["duration"])
	}
	s := songs[0]
	for _, k := range []string{"id", "parent", "isDir", "title", "album", "artist", "track", "discNumber", "year", "genre", "coverArt",
		"size", "contentType", "suffix", "duration", "bitRate", "path", "albumId", "artistId", "type", "isrc", "musicBrainzId", "starred"} {
		if s[k] == nil {
			t.Errorf("song lacks %s", k)
		}
	}
	if s["type"] != "music" || s["isDir"] != false || num(s["duration"]) != 26 || s["suffix"] != "wav" || s["contentType"] != "audio/wav" {
		t.Errorf("song: %v", s)
	}
	if isrc := arr(s["isrc"]); len(isrc) != 1 || isrc[0] != "XX0000000001" {
		t.Errorf("isrc %v", s["isrc"])
	}
	g := obj(ok(t, "getSong", "id", "tr-0002")["song"])
	if g["title"] != "Calibrated Morning" || g["starred"] != nil {
		t.Errorf("getSong: %v", g)
	}
	// Long title and Japanese titles.
	lt := obj(ok(t, "getSong", "id", "tr-0005")["song"])
	if n := len(str(lt["title"])); n < 330 || n > 370 {
		t.Errorf("long title is %d bytes", n)
	}
	jp := obj(ok(t, "getAlbum", "id", "al-3")["album"])
	if jp["name"] != "夜明けの試験信号" || jp["artist"] != "東京サンプル" || str(objs(jp["song"])[0]["title"]) != "第一信号" {
		t.Errorf("japanese album: %v", jp["name"])
	}
	// Gapless album.
	id, tracks := testSrv.GaplessAlbum()
	gap := obj(ok(t, "getAlbum", "id", id)["album"])
	gs := objs(gap["song"])
	if len(gs) != 240 || len(tracks) != 240 || gs[0]["id"] != tracks[0] || gs[239]["title"] != "Movement 240" || num(gs[5]["duration"]) != 2 {
		t.Errorf("gapless album wrong")
	}
	_, hasFF := exec.LookPath("ffmpeg")
	if os.Getenv("GOOBMOCK_NO_FFMPEG") != "" {
		hasFF = fmt.Errorf("disabled")
	}
	wantSuffix := "flac"
	if hasFF != nil {
		wantSuffix = "wav"
	}
	if gs[0]["suffix"] != wantSuffix {
		t.Errorf("gapless suffix %v, want %s", gs[0]["suffix"], wantSuffix)
	}
	mp3 := objs(obj(ok(t, "getAlbum", "id", "al-5")["album"])["song"])
	if hasFF == nil && (mp3[0]["suffix"] != "mp3" || mp3[0]["contentType"] != "audio/mpeg") {
		t.Errorf("mp3 album: %v %v", mp3[0]["suffix"], mp3[0]["contentType"])
	}
}

func TestAlbumListPaging(t *testing.T) {
	seen := map[string]bool{}
	var names []string
	for off := 0; ; off += 5 {
		page := objs(obj(ok(t, "getAlbumList2", "type", "alphabeticalByName", "size", "5", "offset", fmt.Sprint(off))["albumList2"])["album"])
		if len(page) == 0 {
			break
		}
		if len(page) > 5 {
			t.Fatalf("page of %d", len(page))
		}
		for _, a := range page {
			if seen[str(a["id"])] {
				t.Errorf("duplicate %v", a["id"])
			}
			seen[str(a["id"])] = true
			names = append(names, strings.ToLower(str(a["name"])))
		}
	}
	if len(seen) != 17 {
		t.Errorf("paged %d albums, want 17", len(seen))
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] > names[i] {
			t.Errorf("not sorted: %q > %q", names[i-1], names[i])
		}
	}
	def := objs(obj(ok(t, "getAlbumList2", "type", "newest")["albumList2"])["album"])
	if len(def) != 10 {
		t.Errorf("default size gave %d", len(def))
	}
	big := objs(obj(ok(t, "getAlbumList2", "type", "random", "size", "1000")["albumList2"])["album"])
	if len(big) != 17 {
		t.Errorf("random size 1000 gave %d", len(big))
	}
	for _, typ := range []string{"alphabeticalByArtist", "recent", "frequent", "starred"} {
		l := objs(obj(ok(t, "getAlbumList2", "type", typ, "size", "500")["albumList2"])["album"])
		if len(l) == 0 {
			t.Errorf("%s is empty", typ)
		}
	}
	st := objs(obj(ok(t, "getAlbumList2", "type", "starred")["albumList2"])["album"])
	if len(st) != 2 {
		t.Errorf("starred albums: %d", len(st))
	}
	if c := errCode(t, call(t, "getAlbumList2")); c != 10 {
		t.Errorf("missing type: %d", c)
	}
}

func TestSearch3(t *testing.T) {
	sr := obj(ok(t, "search3", "query", "MOVEMENT 24", "songCount", "50")["searchResult3"])
	var titles []string
	for _, s := range objs(sr["song"]) {
		titles = append(titles, str(s["title"]))
	}
	if strings.Join(titles, ",") != "Movement 24,Movement 240" {
		t.Errorf("search: %v", titles)
	}
	sr = obj(ok(t, "search3", "query", "fixtures")["searchResult3"])
	if len(arr(sr["artist"])) != 1 || len(arr(sr["album"])) != 0 {
		t.Errorf("search fixtures: %v", sr)
	}
	// Empty query pages through everything.
	for _, q := range []string{"", `""`} {
		seen := map[string]bool{}
		for off := 0; ; off += 100 {
			sr := obj(ok(t, "search3", "query", q, "songCount", "100", "songOffset", fmt.Sprint(off), "artistCount", "0", "albumCount", "0")["searchResult3"])
			songs := objs(sr["song"])
			if len(arr(sr["artist"])) != 0 || len(arr(sr["album"])) != 0 {
				t.Errorf("count 0 still returned artists/albums")
			}
			if len(songs) == 0 {
				break
			}
			for _, s := range songs {
				seen[str(s["id"])] = true
			}
		}
		if len(seen) != len(testSrv.lib.songs) {
			t.Errorf("query %q: paged %d songs, want %d", q, len(seen), len(testSrv.lib.songs))
		}
	}
	sr = obj(ok(t, "search3", "query", "")["searchResult3"])
	if len(arr(sr["artist"])) != 6 || len(arr(sr["album"])) != 17 || len(arr(sr["song"])) != 20 {
		t.Errorf("default counts: %d %d %d", len(arr(sr["artist"])), len(arr(sr["album"])), len(arr(sr["song"])))
	}
	sr = obj(ok(t, "search3", "query", "filler", "albumCount", "5", "albumOffset", "10")["searchResult3"])
	if len(arr(sr["album"])) != 2 {
		t.Errorf("album offset: %d", len(arr(sr["album"])))
	}
}

func TestPlaylists(t *testing.T) {
	// the library's own playlists (other tests add more to the shared server: run with -count=3 too)
	builtIn := 0
	for _, p := range objs(obj(ok(t, "getPlaylists")["playlists"])["playlist"]) {
		if id := str(p["id"]); id == "pl-1" || id == "pl-2" || id == "pl-3" || id == "pl-4" {
			builtIn++
		}
	}
	if builtIn != 4 {
		t.Fatalf("playlists: %d", builtIn)
	}
	mix := obj(ok(t, "getPlaylist", "id", "pl-1")["playlist"])
	entries := objs(mix["entry"])
	if mix["name"] != "Test Mix" || len(entries) != 10 || num(mix["songCount"]) != 10 {
		t.Errorf("Test Mix: %v entries", len(entries))
	}
	count := map[string]int{}
	for _, e := range entries {
		count[str(e["id"])]++
	}
	if len(count) != 9 {
		t.Errorf("Test Mix should repeat exactly one song: %v", count)
	}
	long := obj(ok(t, "getPlaylist", "id", "pl-2")["playlist"])
	if len(arr(long["entry"])) <= 240 {
		t.Errorf("Long Playlist: %d", len(arr(long["entry"])))
	}
	empty := obj(ok(t, "getPlaylist", "id", "pl-3")["playlist"])
	if len(arr(empty["entry"])) != 0 || num(empty["songCount"]) != 0 {
		t.Errorf("Empty Playlist: %v", empty)
	}
}

func TestStarUnstar(t *testing.T) {
	st := obj(ok(t, "getStarred2")["starred2"])
	if len(arr(st["song"])) != 5 || len(arr(st["album"])) != 2 || len(arr(st["artist"])) != 1 {
		t.Fatalf("initial starred: %d %d %d", len(arr(st["song"])), len(arr(st["album"])), len(arr(st["artist"])))
	}
	ok(t, "star", "id", "tr-0003", "id", "tr-0004", "albumId", "al-2", "artistId", "ar-1")
	st = obj(ok(t, "getStarred2")["starred2"])
	if len(arr(st["song"])) != 7 || len(arr(st["album"])) != 3 || len(arr(st["artist"])) != 2 {
		t.Errorf("after star: %d %d %d", len(arr(st["song"])), len(arr(st["album"])), len(arr(st["artist"])))
	}
	if obj(ok(t, "getSong", "id", "tr-0003")["song"])["starred"] == nil {
		t.Error("tr-0003 not starred")
	}
	ok(t, "unstar", "id", "tr-0003", "id", "tr-0004", "albumId", "al-2", "artistId", "ar-1")
	st = obj(ok(t, "getStarred2")["starred2"])
	if len(arr(st["song"])) != 5 || len(arr(st["album"])) != 2 || len(arr(st["artist"])) != 1 {
		t.Errorf("after unstar: %v", st)
	}
	if c := errCode(t, call(t, "star")); c != 10 {
		t.Errorf("star without id: %d", c)
	}
	if c := errCode(t, call(t, "star", "id", "tr-9999")); c != 70 {
		t.Errorf("star unknown: %d", c)
	}
}

func TestStreamRange(t *testing.T) {
	for _, id := range []string{"tr-0001", "tr-0010", "tr-0250"} {
		song := testSrv.lib.songByID[id]
		q := authParams()
		q.Set("id", id)
		req, _ := http.NewRequest("GET", testHTTP.URL+"/rest/stream.view?"+q.Encode(), nil)
		req.Header.Set("Range", "bytes=0-99")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 206 || len(b) != 100 {
			t.Errorf("%s range: status %d, %d bytes", id, res.StatusCode, len(b))
		}
		if res.Header.Get("Content-Type") != song.ContentType {
			t.Errorf("%s content type %q, want %q", id, res.Header.Get("Content-Type"), song.ContentType)
		}
		if want := fmt.Sprintf("bytes 0-99/%d", song.Size); res.Header.Get("Content-Range") != want {
			t.Errorf("%s Content-Range %q", id, res.Header.Get("Content-Range"))
		}
		magic := map[string]string{"wav": "RIFF", "flac": "fLaC", "mp3": "ID3"}[song.Suffix]
		if !bytes.HasPrefix(b, []byte(magic)) {
			t.Errorf("%s: file does not start with %q", id, magic)
		}
		// Whole file via download.
		res, err = http.Get(testHTTP.URL + "/rest/download?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		n, _ := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if n != song.Size {
			t.Errorf("%s download %d bytes, size %d", id, n, song.Size)
		}
	}
	if testSrv.Requests("stream") < 3 || testSrv.Requests("download") < 3 {
		t.Errorf("request counts: %d %d", testSrv.Requests("stream"), testSrv.Requests("download"))
	}
}

func TestCoverArt(t *testing.T) {
	for _, c := range []struct {
		id   string
		size string
		want int
	}{{"al-1", "", 600}, {"tr-0001", "120", 120}, {"ar-3", "64", 64}, {"pl-1", "600", 600}} {
		q := authParams()
		q.Set("id", c.id)
		if c.size != "" {
			q.Set("size", c.size)
		}
		res, err := http.Get(testHTTP.URL + "/rest/getCoverArt?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		if res.Header.Get("Content-Type") != "image/png" {
			t.Errorf("%s content type %q", c.id, res.Header.Get("Content-Type"))
		}
		img, err := png.Decode(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		if b := img.Bounds(); b.Dx() != c.want || b.Dy() != c.want {
			t.Errorf("%s size %v, want %d", c.id, b, c.want)
		}
	}
}

func lyricsFor(t *testing.T, id string, enhanced bool) []resp {
	t.Helper()
	kv := []string{"id", id}
	if enhanced {
		kv = append(kv, "enhanced", "true")
	}
	return objs(obj(ok(t, "getLyricsBySongId", kv...)["lyricsList"])["structuredLyrics"])
}

func TestLyrics(t *testing.T) {
	wordCued := []string{"tr-0001", "tr-0002", "tr-0003", "tr-0007"}
	for _, id := range wordCued {
		plain := lyricsFor(t, id, false)
		if len(plain) != 1 || plain[0]["synced"] != true || plain[0]["cueLine"] != nil || plain[0]["kind"] != nil {
			t.Fatalf("%s plain: %v", id, plain)
		}
		for _, l := range objs(plain[0]["line"]) {
			if l["end"] != nil || l["start"] == nil {
				t.Errorf("%s plain line: %v", id, l)
			}
		}
		e := lyricsFor(t, id, true)[0]
		if e["kind"] != "main" || e["displayTitle"] == nil || e["displayArtist"] == nil || e["lang"] == nil {
			t.Errorf("%s enhanced header: %v", id, e)
		}
		lines := objs(e["line"])
		cueLines := objs(e["cueLine"])
		if len(cueLines) != len(lines) {
			t.Fatalf("%s: %d cue lines for %d lines", id, len(cueLines), len(lines))
		}
		bigGap := false
		for i, l := range lines {
			if l["end"] == nil {
				t.Errorf("%s line %d has no end", id, i)
			}
			if i > 0 {
				gap := num(l["start"]) - num(lines[i-1]["end"])
				if gap > 1500 {
					bigGap = true
				}
				if step := num(l["start"]) - num(lines[i-1]["start"]); step < 3000 || step > 4000 {
					t.Errorf("%s line %d starts %d ms after the previous", id, i, step)
				}
			}
		}
		if !bigGap {
			t.Errorf("%s has no instrumental break", id)
		}
		for i, cl := range cueLines {
			value := str(cl["value"])
			if num(cl["index"]) != i || value != str(lines[i]["value"]) || num(cl["start"]) != num(lines[i]["start"]) {
				t.Errorf("%s cue line %d header: %v", id, i, cl)
			}
			cues := objs(cl["cue"])
			// Concatenating the words (with any bytes between cues given to
			// the previous word) must give back the line.
			var rebuilt strings.Builder
			for j, c := range cues {
				bs, be := num(c["byteStart"]), num(c["byteEnd"])
				if bs < 0 || be > len(value) || bs >= be {
					t.Fatalf("%s line %d cue %d: bad range %d-%d", id, i, j, bs, be)
				}
				if value[bs:be] != str(c["value"]) {
					t.Errorf("%s line %d cue %d: bytes %q != value %q", id, i, j, value[bs:be], c["value"])
				}
				if j == 0 && bs != 0 {
					t.Errorf("%s line %d: first cue starts at byte %d", id, i, bs)
				}
				next := len(value)
				if j+1 < len(cues) {
					next = num(cues[j+1]["byteStart"])
					if num(cues[j+1]["start"]) < num(c["end"]) {
						t.Errorf("%s line %d: cues overlap in time", id, i)
					}
				}
				rebuilt.WriteString(str(c["value"]))
				rebuilt.WriteString(value[be:next])
				if num(c["start"]) < num(cl["start"]) || num(c["end"]) > num(cl["end"]) {
					t.Errorf("%s line %d cue %d outside line time", id, i, j)
				}
			}
			if rebuilt.String() != value {
				t.Errorf("%s line %d: rebuilt %q != %q", id, i, rebuilt.String(), value)
			}
		}
	}
	// Japanese words: no spaces, so the cue values alone make the line.
	for _, cl := range objs(lyricsFor(t, "tr-0007", true)[0]["cueLine"]) {
		var b strings.Builder
		for _, c := range objs(cl["cue"]) {
			b.WriteString(str(c["value"]))
		}
		if b.String() != str(cl["value"]) || strings.Contains(b.String(), " ") {
			t.Errorf("japanese cues %q vs %q", b.String(), cl["value"])
		}
	}
	// Line-synced only.
	e := lyricsFor(t, "tr-0004", true)[0]
	if e["synced"] != true || e["cueLine"] != nil || objs(e["line"])[0]["end"] == nil {
		t.Errorf("tr-0004 enhanced: %v", e)
	}
	// Unsynced.
	for _, id := range []string{"tr-0005", "tr-0008"} {
		u := lyricsFor(t, id, true)
		if len(u) != 1 || u[0]["synced"] != false || u[0]["cueLine"] != nil || objs(u[0]["line"])[0]["start"] != nil {
			t.Errorf("%s unsynced: %v", id, u)
		}
	}
	// None.
	for _, id := range []string{"tr-0006", "tr-0009", "tr-0010"} {
		if l := lyricsFor(t, id, true); len(l) != 0 {
			t.Errorf("%s should have no lyrics: %v", id, l)
		}
	}
	// getLyrics.
	l := obj(ok(t, "getLyrics", "artist", "the fixtures", "title", "Dummy Variable")["lyrics"])
	if !strings.HasPrefix(str(l["value"]), "x is waiting by the door\n") {
		t.Errorf("getLyrics: %v", l)
	}
	if l := obj(ok(t, "getLyrics", "artist", "Nobody", "title", "Nothing")["lyrics"]); len(l) != 0 {
		t.Errorf("getLyrics none: %v", l)
	}
}

// decodePCM returns a track's interleaved 16-bit samples.
func decodePCM(t *testing.T, s *song) []int16 {
	t.Helper()
	var raw []byte
	if s.Suffix == "wav" {
		b, err := os.ReadFile(s.File)
		if err != nil {
			t.Fatal(err)
		}
		if string(b[0:4]) != "RIFF" || string(b[36:40]) != "data" {
			t.Fatalf("%s: unexpected WAV header", s.ID)
		}
		raw = b[44:]
	} else {
		ff, err := exec.LookPath("ffmpeg")
		if err != nil {
			t.Skip("ffmpeg needed to decode", s.Suffix)
		}
		// Decodes to stdout; nothing is played.
		out, err := exec.Command(ff, "-nostdin", "-v", "error", "-i", s.File, "-f", "s16le", "-acodec", "pcm_s16le", "-").Output()
		if err != nil {
			t.Fatalf("decode %s: %v", s.ID, err)
		}
		raw = out
	}
	pcm := make([]int16, len(raw)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
	}
	return pcm
}

func TestGaplessContinuity(t *testing.T) {
	_, ids := testSrv.GaplessAlbum()
	for _, n := range []int{0, 1, 119, 120, 238, 239} {
		s := testSrv.lib.songByID[ids[n]]
		pcm := decodePCM(t, s)
		if len(pcm) != GaplessFrames*2 {
			t.Fatalf("%s: %d frames, want %d", s.ID, len(pcm)/2, GaplessFrames)
		}
		base := int64(n) * GaplessFrames
		for i := 0; i < GaplessFrames; i++ {
			g := base + int64(i)
			wl := 0.2 * math.Sin(2*math.Pi*float64(g%100)/100) * 32767
			wr := (float64(g%4410)*2/4410 - 1) * 0.2 * 32767
			if math.Abs(float64(pcm[2*i])-wl) > 1 || math.Abs(float64(pcm[2*i+1])-wr) > 1 {
				t.Fatalf("%s frame %d (global %d): got %d/%d want %.0f/%.0f", s.ID, i, g, pcm[2*i], pcm[2*i+1], wl, wr)
			}
		}
		// The sawtooth identifies the frame's position modulo 4410.
		if pos := sawPos(pcm[len(pcm)-1]); int64(pos) != (base+GaplessFrames-1)%4410 {
			t.Errorf("%s: sawtooth says position %v", s.ID, pos)
		}
	}
	// Boundaries: the last frame of n and the first of n+1 are consecutive.
	for _, n := range []int{0, 119, 238} {
		a := decodePCM(t, testSrv.lib.songByID[ids[n]])
		b := decodePCM(t, testSrv.lib.songByID[ids[n+1]])
		posA := sawPos(a[len(a)-1])
		posB := sawPos(b[1])
		if (posA+1)%4410 != posB {
			t.Errorf("boundary %d/%d: sawtooth positions %d then %d", n+1, n+2, posA, posB)
		}
		// Left: the sine continues, frame (n+1)*88200 is phase 0.
		if b[0] != 0 || a[len(a)-2] != quantize(0.2*math.Sin(2*math.Pi*99/100)) {
			t.Errorf("boundary %d/%d: sine %d then %d", n+1, n+2, a[len(a)-2], b[0])
		}
	}
}

func TestScrobble(t *testing.T) {
	before := len(testSrv.Scrobbles())
	ok(t, "scrobble", "id", "tr-0001", "submission", "false")
	ok(t, "scrobble", "id", "tr-0002", "id", "tr-0003", "time", "1700000000000", "time", "1700000001000")
	got := testSrv.Scrobbles()[before:]
	if len(got) != 3 {
		t.Fatalf("scrobbles: %v", got)
	}
	if got[0].ID != "tr-0001" || got[0].Submission || got[0].Time < time.Now().Add(-time.Minute).UnixMilli() {
		t.Errorf("first: %+v", got[0])
	}
	if got[1] != (Scrobble{"tr-0002", true, 1700000000000}) || got[2] != (Scrobble{"tr-0003", true, 1700000001000}) {
		t.Errorf("submissions: %+v", got[1:])
	}
	if c := errCode(t, call(t, "scrobble", "id", "tr-9999")); c != 70 {
		t.Errorf("unknown id: %d", c)
	}
	if c := errCode(t, call(t, "scrobble")); c != 10 {
		t.Errorf("no id: %d", c)
	}
}

func TestDelay(t *testing.T) {
	testSrv.SetDelay(300 * time.Millisecond)
	defer testSrv.SetDelay(0)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", testHTTP.URL+"/rest/ping?"+authParams().Encode(), nil)
	if _, err := http.DefaultClient.Do(req); err == nil {
		t.Error("expected a timeout")
	}
}

func TestRegenerateReuses(t *testing.T) {
	s := testSrv.lib.songByID["tr-0010"]
	before, _ := os.Stat(s.File)
	start := time.Now()
	s2, err := New(testDir)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("second New took %s", d)
	}
	after, _ := os.Stat(s2.lib.songByID["tr-0010"].File)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("file was regenerated")
	}
	if s2.lib.songByID["tr-0010"].Size != s.Size {
		t.Error("size differs on reuse")
	}
}

func TestUnknownEndpoint(t *testing.T) {
	res, err := http.Get(testHTTP.URL + "/rest/nope?" + authParams().Encode())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("status %d", res.StatusCode)
	}
}

// sawPos recovers a frame's position modulo 4410 from the sawtooth sample.
func sawPos(v int16) int {
	return int(math.Round((float64(v)/32767/0.2 + 1) * 4410 / 2))
}

func TestHomeAndArtistExtras(t *testing.T) {
	top := objs(obj(ok(t, "getTopSongs", "artist", "The Fixtures", "count", "3")["topSongs"])["song"])
	if len(top) == 0 || len(top) > 3 {
		t.Errorf("top songs: %d", len(top))
	}
	info := obj(ok(t, "getArtistInfo2", "id", "ar-1", "count", "2")["artistInfo2"])
	if sim := objs(info["similarArtist"]); len(sim) != 2 || sim[0]["id"] == "ar-1" {
		t.Errorf("similar: %v", sim)
	}
	if r := objs(obj(ok(t, "getRandomSongs", "size", "7")["randomSongs"])["song"]); len(r) != 7 {
		t.Errorf("random: %d", len(r))
	}
	huge := obj(ok(t, "getPlaylist", "id", "pl-4")["playlist"])
	if n := len(arr(huge["entry"])); n < 1000 {
		t.Errorf("huge playlist: %d", n)
	}
}

func TestPlaylistEdits(t *testing.T) {
	p := obj(ok(t, "createPlaylist", "name", "Made Here", "songId", "tr-0001", "songId", "tr-0002")["playlist"])
	id := p["id"].(string)
	ok(t, "updatePlaylist", "playlistId", id, "songIdToAdd", "tr-0003", "songIndexToRemove", "0")
	got := objs(obj(ok(t, "getPlaylist", "id", id)["playlist"])["entry"])
	if len(got) != 2 || got[0]["id"] != "tr-0002" || got[1]["id"] != "tr-0003" {
		t.Errorf("after edit: %v", got)
	}
}

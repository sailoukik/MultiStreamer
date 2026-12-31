package subsonic

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

var audio = bytes.Repeat([]byte("0123456789abcdef"), 40_000) // larger than one relay chunk

func testServer(t *testing.T, h http.HandlerFunc) (*Provider, Credentials) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		_ = r.ParseForm()
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	creds, err := NewCredentials(srv.URL+"/", "ann", "s3cret-pw")
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(creds)
	if err != nil {
		t.Fatal(err)
	}
	return p, creds
}

func reply(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok"`+body+`}}`)
}

func TestSearchMapsResults(t *testing.T) {
	p, creds := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.Method != http.MethodPost {
			t.Errorf("credentials must be posted, got %s %s", r.Method, r.URL)
		}
		if r.PostForm.Get("query") != "a&b" || r.PostForm.Get("t") == "" || r.PostForm.Get("p") != "" {
			t.Errorf("form = %v", r.PostForm)
		}
		reply(w, `,"searchResult3":{"song":[
			{"id":"1","title":"Hi\u001b[31m","artist":"A","suffix":"flac","bitDepth":24,"samplingRate":96000,"duration":61,"year":1999},
			{"id":"2","title":"Lo","suffix":"mp3","bitRate":320}],
			"album":[{"id":"9","name":"Al","songCount":2}],"artist":[{"id":"7","name":"A"}]}`)
	})
	if strings.Contains(creds.Token+creds.Salt+creds.URL, "s3cret") {
		t.Fatal("credentials contain the password")
	}
	r, err := p.Search(t.Context(), "a&b")
	if err != nil {
		t.Fatal(err)
	}
	a, b := r.Tracks[0], r.Tracks[1]
	if a.ID != "subsonic:1" || a.LocalQuality() != "FLAC 24/96" || a.Duration != 61*time.Second || a.ReleaseDate != "1999" || strings.Contains(a.Title, "\x1b") {
		t.Errorf("track = %+v", a)
	}
	if b.LocalQuality() != "MP3 320" || r.Albums[0].ID != "subsonic-album:9" || r.Artists[0].ID != "subsonic-artist:7" {
		t.Errorf("result = %+v", r)
	}
	if a.ArtworkURL != "" {
		t.Error("artwork URLs carry credentials and must not be shared")
	}
}

func TestLibraryIsPaged(t *testing.T) {
	const total = pageSize + 3
	p, _ := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := pageSize
		if r.PostForm.Get("songOffset") != "0" {
			n = total - pageSize
		}
		reply(w, `,"searchResult3":{"song":[`+strings.TrimSuffix(strings.Repeat(`{"id":"x"},`, n), ",")+`]}`)
	})
	tracks, err := p.GetLibraryTracks(t.Context())
	if err != nil || len(tracks) != total {
		t.Fatalf("got %d tracks, %v, want %d", len(tracks), err, total)
	}
}

func TestErrorsAreClearAndHideCredentials(t *testing.T) {
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"login": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":40,"message":"x"}}}`)
		}, "wrong user name or password"},
		"not subsonic": {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }, "does not answer like a Subsonic server"},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
		}, "redirects"},
		"http error": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }, "502"},
	} {
		p, _ := testServer(t, tc.h)
		if err := p.Ping(t.Context()); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	err := cleanErr(&url.Error{Op: "Get", URL: "http://h/?t=token", Err: io.ErrUnexpectedEOF})
	if strings.Contains(err.Error(), "token") {
		t.Errorf("error leaks the URL: %v", err)
	}
}

func TestServerURLIsChecked(t *testing.T) {
	for _, bad := range []string{"", "music.example.com", "ftp://h", "https://u:p@h", "https://h/?x=1"} {
		if _, err := NewCredentials(bad, "u", "p"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if c, err := NewCredentials(" https://h/music/ ", "u", "p"); err != nil || c.URL != "https://h/music" {
		t.Errorf("got %q, %v", c.URL, err)
	}
}

func TestRatings(t *testing.T) {
	var called []string
	p, _ := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		called = append(called, r.URL.Path+" "+r.PostForm.Get("id"))
		reply(w, `,"song":{"id":"5","starred":"2026-01-01T00:00:00Z"}`)
	})
	if err := p.SetSongRating(t.Context(), "subsonic:5", provider.RatingLoved); err != nil || called[0] != "/rest/star.view 5" {
		t.Errorf("star: %v %v", called, err)
	}
	if p.SetSongRating(t.Context(), "subsonic:5", provider.RatingDisliked) == nil || len(called) != 1 {
		t.Error("dislike must be refused without touching the server")
	}
	if r, err := p.GetSongRating(t.Context(), "subsonic:5"); err != nil || r != provider.RatingLoved {
		t.Errorf("rating = %v, %v", r, err)
	}
}

func TestRelay(t *testing.T) {
	p, creds := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("format") != "raw" {
			t.Errorf("stream was not asked for in its original format: %v", q)
		}
		if r.URL.Query().Get("id") == "gone" {
			reply(w, `,"error":{"code":70}`)
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(audio))
	})
	relay, err := NewRelay(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = relay.Close() }()
	get := func(u, rng string) (int, []byte) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, u, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	u, err := relay.Resolve(provider.Track{ID: "subsonic:a/b?c&d"})
	if err != nil || strings.Contains(u, creds.Token) || strings.Contains(u, "ann") {
		t.Fatalf("url = %q, %v", u, err)
	}
	if code, b := get(u, ""); code != 200 || !bytes.Equal(b, audio) {
		t.Errorf("full: %d, %d bytes", code, len(b))
	}
	if code, b := get(u, "bytes=100000-"); code != 206 || !bytes.Equal(b, audio[100000:]) {
		t.Errorf("range: %d, %d bytes", code, len(b))
	}
	gone, _ := relay.Resolve(provider.Track{ID: "subsonic:gone"})
	if code, _ := get(gone, ""); code != 404 {
		t.Errorf("missing track: %d, want 404", code)
	}
	parsed, _ := url.Parse(u)
	if code, _ := get("http://"+parsed.Host+"/range/guess/"+u[strings.LastIndex(u, "/")+1:], ""); code != 404 {
		t.Errorf("request without the secret: %d, want 404", code)
	}
	if _, err := relay.Resolve(provider.Track{ID: "local:/x"}); err == nil {
		t.Error("resolved a track from another source")
	}
}

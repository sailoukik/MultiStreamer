package browserless

import (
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

	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/player/browserless/license"
	"github.com/sailoukik/MultiStreamer/internal/provider/apple"
	"github.com/sailoukik/MultiStreamer/internal/provider/local"
)

// ownFilesPlayer returns a player with two FLACs in a folder named "Secret", and
// a fake Apple that knows no song. requests lists everything sent to it.
func ownFilesPlayer(t *testing.T) (p *Player, sink *hybridSpySink, ids []string, requests func() string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Secret")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"One", "Two"} {
		writeTestFLAC(t, filepath.Join(dir, n+".flac"), 3*time.Minute, map[string]string{"TITLE": n, "ARTIST": "Me", "ALBUM": n})
	}
	files, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	tracks, _ := files.GetLibraryTracks(t.Context())
	for _, tr := range tracks {
		ids = append(ids, tr.ID)
	}

	var mu sync.Mutex
	var log strings.Builder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		uri, _ := url.QueryUnescape(r.URL.String())
		mu.Lock()
		log.WriteString(uri + " " + string(body) + "\n")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"songList":[]}`))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{AppleDeveloperToken: "dev", AppleUserToken: "user"}
	prov := apple.New(cfg)
	prov.SetBaseURL(srv.URL)
	lic := license.NewClientWithHTTP(cfg, &http.Client{
		Transport: rewriteTransport{target: srv.URL, rt: srv.Client().Transport}, Timeout: 5 * time.Second,
	})
	streamer, err := NewStreamServer(nil, lic)
	if err != nil {
		t.Fatal(err)
	}
	sink = &hybridSpySink{playCh: make(chan string, 4), nextCh: make(chan string, 4)}
	p = &Player{
		cfg: cfg, provider: prov, licClient: lic, streamer: streamer, sink: sink,
		doneCh: make(chan struct{}), state: player.State{Bitrate: 256},
	}
	p.SetLocalLibrary(files.Track)
	t.Cleanup(func() { _ = p.Close() })
	return p, sink, ids, func() string {
		mu.Lock()
		defer mu.Unlock()
		return log.String()
	}
}

func waitURI(t *testing.T, ch chan string, id string) {
	t.Helper()
	want := localFileURI(strings.TrimPrefix(id, "local:"))
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s was never handed to the audio engine", want)
	}
}

func TestOwnFilesPlayGaplesslyInTheAppleQueue(t *testing.T) {
	p, sink, ids, requests := ownFilesPlayer(t)
	if err := p.SetQueue(ids); err != nil {
		t.Fatal(err)
	}
	waitURI(t, sink.playCh, ids[0])
	waitURI(t, sink.nextCh, ids[1])
	st, _ := p.GetState()
	if st.Track == nil || st.Track.Title != "One" || st.Track.LocalFormat != "FLAC" || st.Track.LocalPath == "" {
		t.Fatalf("track = %+v", st.Track)
	}
	if r := requests(); r != "" {
		t.Errorf("own files must not involve Apple, but it got: %s", r)
	}
}

func TestMissingOwnFileIsSkippedWithoutTellingApple(t *testing.T) {
	p, sink, ids, requests := ownFilesPlayer(t)
	if err := os.Remove(strings.TrimPrefix(ids[0], "local:")); err != nil {
		t.Fatal(err)
	}
	states := p.Subscribe()
	if err := p.SetQueue([]string{ids[0], "12345", ids[1]}); err != nil {
		t.Fatal(err)
	}
	waitURI(t, sink.playCh, ids[1]) // the Apple song is unknown to the fake
	r := requests()
	if !strings.Contains(r, "12345") {
		t.Error("the Apple song was never looked up")
	}
	if strings.Contains(r, "local:") || strings.Contains(r, "Secret") {
		t.Errorf("a file path was sent to Apple: %s", r)
	}
	for deadline := time.After(time.Second); ; {
		select {
		case s := <-states:
			if s.SkippedID == ids[0] {
				return
			}
		case <-deadline:
			t.Fatal("the skipped file was not reported")
		}
	}
}

func TestRestoredOwnFilePlaysWithoutTheLibrary(t *testing.T) {
	p, sink, ids, requests := ownFilesPlayer(t)
	p.SetLocalLibrary(nil)
	tracks := p.resolveTracksForIDs(t.Context(), ids[:1])
	if tracks[0].CatalogID != "" {
		t.Errorf("CatalogID = %q; it would be sent to Apple", tracks[0].CatalogID)
	}
	if err := p.RestoreQueue(player.QueueSnapshot{Tracks: tracks}); err != nil {
		t.Fatal(err)
	}
	if err := p.Play(); err != nil {
		t.Fatal(err)
	}
	waitURI(t, sink.playCh, ids[0])
	if r := requests(); r != "" {
		t.Errorf("Apple got: %s", r)
	}
}

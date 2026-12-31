//go:build linux

package subsonic_test

import (
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/player/local"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/provider/multi"
	"github.com/sailoukik/MultiStreamer/internal/provider/subsonic"
)

// TestLiveServer runs against a real server holding the test library described
// in CLAUDE.md. It writes playlists and stars, so never point it at your own.
func TestLiveServer(t *testing.T) {
	server := os.Getenv("SUBSONIC_TEST_URL")
	if server == "" {
		t.Skip("SUBSONIC_TEST_URL is not set")
	}
	t.Setenv("MULTISTREAMER_NULL_AUDIO", "1")
	if _, err := subsonic.New(subsonic.Credentials{URL: server}); err == nil {
		t.Fatal("empty login accepted")
	}
	bad, _ := subsonic.NewCredentials(server, "admin", "wrong")
	badProv, _ := subsonic.New(bad)
	if err := badProv.Ping(t.Context()); err == nil || err.Error() != "wrong user name or password" {
		t.Fatalf("wrong password: %v", err)
	}
	creds, err := subsonic.NewCredentials(server, "admin", os.Getenv("SUBSONIC_TEST_PASSWORD"))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := subsonic.New(creds)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	p := multi.New(multi.Source{Provider: sub, Owns: multi.HasPrefix(subsonic.Prefixes()...)})
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	all, err := p.GetLibraryTracks(ctx)
	must("library", err)
	res, err := p.Search(ctx, "Hi Res")
	must("search", err)
	if len(all) != 3 || len(res.Tracks) != 1 || res.Tracks[0].LocalQuality() != "FLAC 24/96" {
		t.Fatalf("library %d tracks, search %+v", len(all), res.Tracks)
	}
	res, err = p.Search(ctx, "Alpha")
	must("album search", err)
	tracks, err := p.GetAlbumTracks(ctx, res.Albums[0].ID)
	must("album", err)
	if len(tracks) != 2 || tracks[1].Title != "Second Song" {
		t.Fatalf("album tracks = %+v", tracks)
	}
	pl, err := p.CreatePlaylist(ctx, "live test", []string{tracks[0].ID})
	must("create playlist", err)
	must("add to playlist", p.AddToPlaylist(ctx, pl.ID, tracks[1].ID))
	got, err := p.GetPlaylistTracks(ctx, pl.ID)
	must("playlist", err)
	if len(got) != 2 {
		t.Fatalf("playlist has %d tracks, want 2", len(got))
	}
	must("star", p.SetSongRating(ctx, tracks[0].ID, provider.RatingLoved))
	if r, err := p.GetSongRating(ctx, tracks[0].ID); err != nil || r != provider.RatingLoved {
		t.Fatalf("rating = %v, %v", r, err)
	}
	groups, err := p.GetRecommendations(ctx)
	must("recommendations", err)
	if len(groups) == 0 {
		t.Fatal("no recommendations")
	}

	relay, err := subsonic.NewRelay(sub)
	must("relay", err)
	defer func() { _ = relay.Close() }()
	if file := os.Getenv("SUBSONIC_TEST_FILE"); file != "" {
		want, err := os.ReadFile(file) //nolint:gosec // chosen by whoever runs the test
		must("original", err)
		u, _ := relay.Resolve(tracks[0])
		resp, err := http.Get(u) //nolint:gosec,noctx // loopback relay
		must("stream", err)
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != string(want) {
			t.Fatalf("stream is not the original file: %d bytes, want %d", len(body), len(want))
		}
	}

	plyr, err := local.New(nil)
	must("player", err)
	defer func() { _ = plyr.Close() }()
	plyr.AddSource(subsonic.TrackPrefix, relay.Resolve)
	plyr.SetLookup(p.Track)
	waitFor := func(what string, ok func(*player.State) bool) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			st, _ := plyr.GetState()
			if st.Error != "" {
				t.Fatalf("%s: player error: %s", what, st.Error)
			}
			if ok(st) {
				return
			}
		}
		st, _ := plyr.GetState()
		t.Fatalf("%s: timed out at %v in %+v", what, st.Position, st.Track)
	}
	must("queue", plyr.SetQueue([]string{tracks[0].ID, tracks[1].ID}))
	waitFor("start", func(s *player.State) bool { return s.Position > 300*time.Millisecond })
	must("seek", plyr.Seek(17*time.Second))
	waitFor("seek", func(s *player.State) bool { return s.Position >= 17*time.Second && s.Position < 19*time.Second })
	waitFor("gapless change", func(s *player.State) bool {
		return s.Track.ID == tracks[1].ID && s.Position > 300*time.Millisecond && s.Position < 3*time.Second
	})
	must("seek back", plyr.Seek(0))
	waitFor("seek back", func(s *player.State) bool { return s.Position < time.Second })
}

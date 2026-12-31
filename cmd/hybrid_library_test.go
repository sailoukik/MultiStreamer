package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/discovery"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
)

type fakeApple struct {
	appleSource // panics on anything a test does not expect
	asked       []string
}

func (f *fakeApple) Name() string { return "Apple Music" }
func (f *fakeApple) Search(context.Context, string) (*provider.SearchResult, error) {
	return &provider.SearchResult{Tracks: []provider.Track{{ID: "111", Title: "Streamed song"}}}, nil
}
func (f *fakeApple) GetSongArtistID(_ context.Context, id string) (string, error) {
	f.asked = append(f.asked, id)
	return "artist", nil
}
func (f *fakeApple) SetSongRating(_ context.Context, id string, _ provider.Rating) error {
	f.asked = append(f.asked, id)
	return nil
}

func TestHybridLibraryCombinesBothSources(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	files := localProvider.Unscanned(dir)
	apple := &fakeApple{}
	lib := newHybridLibrary(files, apple)
	if err := os.WriteFile(filepath.Join(dir, "Own song.wav"), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := files.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	res, err := lib.Search(t.Context(), "song")
	if err != nil || len(res.Tracks) != 2 {
		t.Fatalf("search = %+v, %v", res, err)
	}
	own, streamed := res.Tracks[0].ID, res.Tracks[1].ID
	if _, ok := files.Track(own); !ok || streamed != "111" {
		t.Fatalf("ids = %s, %s", own, streamed)
	}
	for _, id := range []string{own, streamed} {
		if err := lib.SetSongRating(t.Context(), id, provider.RatingLoved); err != nil {
			t.Fatal(err)
		}
	}
	var similar discovery.SimilarArtistsProvider = lib // Discovery checks for this
	if _, err := similar.GetSongArtistID(t.Context(), own); err == nil {
		t.Error("an own file has no Apple artist")
	}
	if id, err := similar.GetSongArtistID(t.Context(), streamed); err != nil || id != "artist" {
		t.Errorf("similar lookups must reach Apple: %q, %v", id, err)
	}
	for _, id := range apple.asked {
		if id != streamed {
			t.Errorf("Apple was asked about %s", id)
		}
	}
}

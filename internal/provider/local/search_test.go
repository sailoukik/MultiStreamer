package local_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/provider/local"
)

func searchLibrary(t *testing.T) *local.Provider {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	add := func(file string, tags ...string) {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		comments := map[string]string{}
		for i, k := range []string{"TITLE", "ARTIST", "ALBUM", "TRACKNUMBER", "ALBUMARTIST"} {
			if i < len(tags) {
				comments[k] = tags[i]
			}
		}
		writeSyntheticFLAC(t, path, time.Second, comments)
	}
	add("ann/2.flac", "Alpha Song", "Ann feat. Bob", "Hits", "2", "Ann")
	add("ann/1.flac", "Zulu Song", "Ann", "Hits", "1", "Ann")
	add("cat/1.flac", "Other", "Cat", "Hits", "1", "Cat")
	add("mix/CD1/1.flac", "One", "Dee", "Party", "1")
	add("mix/CD2/1.flac", "Two", "Eve", "Party", "2")
	p, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func albumNames(albums []provider.Album) []string {
	var out []string
	for _, a := range albums {
		out = append(out, a.Artist+"/"+a.Title)
	}
	slices.Sort(out)
	return out
}

func TestSearchFindsAlbumsAndArtists(t *testing.T) {
	p := searchLibrary(t)
	for query, want := range map[string]struct{ artists, albums string }{
		"hits":     {"", "Ann/Hits,Cat/Hits"}, // same title, two albums
		"ANN":      {"Ann", "Ann/Hits"},       // the guest credit is not an artist
		"hits ann": {"", "Ann/Hits"},          // any word order
		"party":    {"", "Various Artists/Party"},
		"eve":      {"Eve", ""},
		"  ":       {"", ""},
	} {
		r, err := p.Search(t.Context(), query)
		if err != nil {
			t.Fatal(err)
		}
		var artists []string
		for _, a := range r.Artists {
			artists = append(artists, a.Name)
		}
		if got := strings.Join(artists, ","); got != want.artists {
			t.Errorf("%q: artists %q, want %q", query, got, want.artists)
		}
		if got := strings.Join(albumNames(r.Albums), ","); got != want.albums {
			t.Errorf("%q: albums %q, want %q", query, got, want.albums)
		}
	}
	r, _ := p.Search(t.Context(), "one")
	if len(r.Tracks) != 1 || r.Tracks[0].Title != "One" {
		t.Errorf("song search found %+v", r.Tracks)
	}
}

func TestOpeningArtistsAndAlbums(t *testing.T) {
	p := searchLibrary(t)
	albums, err := p.GetArtistAlbums(t.Context(), "local-artist:"+"ann")
	if err != nil || len(albums) != 1 || albums[0].TrackCount != 2 {
		t.Fatalf("albums = %+v, %v", albums, err)
	}
	tracks, err := p.GetAlbumTracks(t.Context(), albums[0].ID)
	if err != nil || len(tracks) != 2 || tracks[0].Title != "Zulu Song" {
		t.Fatalf("want Ann's two songs in track order, got %+v, %v", tracks, err)
	}
	if albums, _ = p.GetArtistAlbums(t.Context(), "local-artist:"+"Eve"); len(albums) != 1 || albums[0].TrackCount != 2 {
		t.Fatalf("a compilation split over two disc folders is one album, got %+v", albums)
	}
	if tracks, _ = p.GetAlbumTracks(t.Context(), "local-album:"+"Hits"); len(tracks) != 3 {
		t.Fatalf("a bare title matches every album with it, got %d songs", len(tracks))
	}
}

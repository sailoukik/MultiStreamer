package multi

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

type fake struct {
	provider.Provider // panics on anything a test does not expect
	name              string
	err               error
	calls             []string
}

func (f *fake) Name() string          { return f.name }
func (f *fake) IsAuthenticated() bool { return f.err == nil }
func (f *fake) track() provider.Track { return provider.Track{ID: f.name + ":1", Title: f.name} }
func (f *fake) Search(context.Context, string) (*provider.SearchResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &provider.SearchResult{Tracks: []provider.Track{f.track()}, Albums: []provider.Album{{ID: f.name + ":al"}}}, nil
}
func (f *fake) GetLibraryTracks(context.Context) ([]provider.Track, error) {
	return []provider.Track{f.track()}, f.err
}
func (f *fake) GetAlbumTracks(_ context.Context, id string) ([]provider.Track, error) {
	f.calls = append(f.calls, "album "+id)
	return []provider.Track{{ID: f.name + ":from-album"}}, f.err
}
func (f *fake) CreatePlaylist(_ context.Context, name string, _ []string) (provider.Playlist, error) {
	f.calls = append(f.calls, "create "+name)
	return provider.Playlist{Name: name}, nil
}
func (f *fake) AddToPlaylist(_ context.Context, pl, tr string) error {
	f.calls = append(f.calls, "add "+pl+" "+tr)
	return nil
}

func pair() (*fake, *fake, *Provider) {
	a, b := &fake{name: "a"}, &fake{name: "b"}
	return a, b, New(Source{a, HasPrefix("a:")}, Source{b, HasPrefix("b:")})
}

func TestSearchMergesInSourceOrder(t *testing.T) {
	_, _, p := pair()
	r, err := p.Search(t.Context(), "x")
	if err != nil || len(r.Tracks) != 2 || r.Tracks[0].ID != "a:1" || r.Tracks[1].ID != "b:1" || len(r.Albums) != 2 {
		t.Fatalf("got %+v, %v", r, err)
	}
	if tr, ok := p.Track("b:1"); !ok || tr.Title != "b" {
		t.Fatalf("Track(b:1) = %+v, %v", tr, ok)
	}
}

func TestOneFailingSourceIsAWarning(t *testing.T) {
	a, b, p := pair()
	b.err = errors.New("server down")
	r, err := p.Search(t.Context(), "x")
	if err != nil || len(r.Tracks) != 1 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "b: server down") {
		t.Fatalf("got %+v, %v", r, err)
	}
	if tracks, err := p.GetLibraryTracks(t.Context()); err != nil || len(tracks) != 1 {
		t.Fatalf("library = %v, %v", tracks, err)
	}
	a.err = b.err
	if _, err := p.Search(t.Context(), "x"); !errors.Is(err, b.err) {
		t.Fatalf("err = %v, want the source error when all fail", err)
	}
}

func TestIDsGoToTheirOwner(t *testing.T) {
	a, b, p := pair()
	if _, err := p.GetAlbumTracks(t.Context(), "b:al"); err != nil {
		t.Fatal(err)
	}
	if len(a.calls) != 0 || len(b.calls) != 1 {
		t.Fatalf("calls a=%v b=%v", a.calls, b.calls)
	}
	if _, ok := p.Track("b:from-album"); !ok {
		t.Fatal("album tracks were not remembered")
	}
	if _, err := p.GetAlbumTracks(t.Context(), "zzz"); err == nil {
		t.Fatal("unknown ID was accepted")
	}
	catchAll := New(Source{a, HasPrefix("a:")}, Source{Provider: b})
	if _, err := catchAll.GetAlbumTracks(t.Context(), "zzz"); err != nil || len(b.calls) != 2 {
		t.Fatalf("catch-all source not used: %v %v", b.calls, err)
	}
}

func TestPlaylistsStayInOneSource(t *testing.T) {
	a, b, p := pair()
	if _, err := p.CreatePlaylist(t.Context(), "mix", []string{"a:1", "b:1"}); err == nil {
		t.Fatal("mixed playlist was accepted")
	}
	if err := p.AddToPlaylist(t.Context(), "a:pl", "b:1"); err == nil {
		t.Fatal("track was added to another source's playlist")
	}
	if len(a.calls)+len(b.calls) != 0 {
		t.Fatalf("calls a=%v b=%v, want none", a.calls, b.calls)
	}
	if _, err := p.CreatePlaylist(t.Context(), "ok", []string{"b:1"}); err != nil || len(b.calls) != 1 {
		t.Fatalf("calls = %v, err = %v", b.calls, err)
	}
}

func TestSingleSourceKeepsItsName(t *testing.T) {
	a, _, p := pair()
	if got := New(Source{Provider: a}).Name(); got != "a" {
		t.Fatalf("Name() = %q", got)
	}
	if got := p.Name(); got != "a + b" {
		t.Fatalf("Name() = %q", got)
	}
}

func TestSearchInAsksOnlyThatSource(t *testing.T) {
	a, _, p := pair()
	a.err = errors.New("must not matter")
	r, err := p.SearchIn(t.Context(), "b", "x")
	if err != nil || len(r.Tracks) != 1 || r.Tracks[0].ID != "b:1" {
		t.Fatalf("got %+v, %v", r, err)
	}
	if _, ok := p.Track("b:1"); !ok {
		t.Error("the found track cannot be queued: it was not remembered")
	}
	if _, err := p.SearchIn(t.Context(), "c", "x"); err == nil {
		t.Error("an unknown source was accepted")
	}
}

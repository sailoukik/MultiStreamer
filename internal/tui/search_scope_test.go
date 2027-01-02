package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/tui/views"
)

type scopedProvider struct {
	provider.Provider
	asked []string
}

func (p *scopedProvider) SearchSources() []string { return []string{localSource, "YouTube Music"} }
func (p *scopedProvider) SearchIn(_ context.Context, source, _ string) (*provider.SearchResult, error) {
	p.asked = append(p.asked, source)
	return &provider.SearchResult{Tracks: []provider.Track{{ID: source, Title: source}}}, nil
}
func (p *scopedProvider) Search(context.Context, string) (*provider.SearchResult, error) {
	p.asked = append(p.asked, "")
	return &provider.SearchResult{}, nil
}

func TestSearchSourcesAreSeparate(t *testing.T) {
	m := newModel(nil)
	prov := &scopedProvider{}
	m.provider = prov
	m.mode = modeSearch
	m.searchQuery = "song"

	search := func() tea.Msg {
		_, cmd := m.Update(searchDebounceMsg{query: m.searchQuery, gen: m.searchGen})
		return cmd()
	}
	mine := search()
	m.Update(mine)
	if got := m.search.Results(); len(got) != 1 || got[0].ID != localSource {
		t.Fatalf("the first search must cover the user's files only, got %+v", got)
	}
	if line := m.searchTabs(200); !strings.Contains(line, "[My files]") {
		t.Errorf("tabs do not show the source: %q", line)
	}

	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m.Update(mine) // arrives late, for the source just left
	if got := m.search.Results(); len(got) != 0 {
		t.Fatalf("results of the previous source were shown: %+v", got)
	}
	m.Update(search())
	if got := m.search.Results(); len(got) != 1 || got[0].ID != "YouTube Music" {
		t.Fatalf("got %+v", got)
	}
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	search()
	if want := localSource + ",YouTube Music,"; strings.Join(prov.asked, ",") != want {
		t.Fatalf("asked %q, want %q", prov.asked, want)
	}
}

func TestRefreshKey(t *testing.T) {
	m := newModel(nil)
	calls := 0
	m.onRefresh = func(context.Context) (LibraryChange, error) {
		calls++
		return LibraryChange{Added: 2, Removed: 1}, nil
	}
	m.mode = modeSearch // works while typing too
	cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyF5})
	if cmd == nil || m.handleKey(tea.KeyPressMsg{Code: tea.KeyF5}) != nil {
		t.Fatal("want one refresh at a time")
	}
	m.Update(cmd())
	if calls != 1 || m.refreshing || !strings.Contains(m.errMsg, "2 added, 1 removed") {
		t.Fatalf("calls %d, refreshing %v, message %q", calls, m.refreshing, m.errMsg)
	}
}

func TestSearchFilter(t *testing.T) {
	m := newModel(nil)
	m.search.SetSize(80, 20)
	m.search.SetResults(&provider.SearchResult{
		Tracks: []provider.Track{{ID: "t", Title: "T"}}, Albums: []provider.Album{{ID: "al", Title: "A"}},
		Artists: []provider.Artist{{ID: "ar", Name: "R"}},
	}, false, nil)
	m.mode, m.searchQuery = modeSearch, "x"
	next := func() { m.handleKey(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}) }
	next()
	next()
	if m.search.Kind() != views.SearchAlbums || m.search.SelectedAlbum() == nil || m.search.SectionCount() != 1 {
		t.Fatal("want only albums")
	}
	next()
	if m.search.SelectedArtist() == nil {
		t.Fatal("want only artists")
	}
	next()
	if out := strings.Join(m.searchLines(80, 10), "\n"); !strings.Contains(out, "no playlists found") {
		t.Fatalf("got %q", out)
	}
}

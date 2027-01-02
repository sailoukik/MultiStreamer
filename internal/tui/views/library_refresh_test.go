package views

import (
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func TestLibraryRefreshKeepsPlace(t *testing.T) {
	song := func(id, album string) provider.Track {
		return provider.Track{ID: id, Title: id, Artist: "A", Album: album}
	}
	m := NewLibrary(nil)
	m.SetSize(80, 40)
	m.selectedSection = sectionAlbums
	load := func(tracks ...provider.Track) {
		m.Update(libraryTracksLoadedMsg{
			generation: m.libraryRequestGeneration, section: m.libraryRequestSection, kind: m.libraryRequestKind, tracks: tracks,
		})
	}
	m.loadLibraryTracks()
	load(song("x1", "X"), song("y1", "Y"), song("y2", "Y"))
	m.list.Select(1)
	m.openSelectedItem()
	m.drillList.Select(1)

	if m.Refresh() == nil {
		t.Fatal("an open list must reload")
	}
	load(song("new", "New"), song("x1", "X"), song("y0", "Y"), song("y1", "Y"), song("y2", "Y"))
	if !m.InTracksPane() || m.drillTitle != "Y" || len(m.drillTracks) != 3 || m.drillList.Index() != 2 {
		t.Fatalf("pane %v, album %q, %d songs, selected %d", m.pane, m.drillTitle, len(m.drillTracks), m.drillList.Index())
	}

	m.Refresh()
	load(song("x1", "X")) // the open album is gone
	if m.InTracksPane() || len(m.list.Items()) != 1 || m.refreshing {
		t.Fatalf("want the album list, pane %v with %d albums", m.pane, len(m.list.Items()))
	}
}

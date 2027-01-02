package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

type fakeFolder struct {
	change    LibraryChange
	refreshed int
	undone    int
}

func (f *fakeFolder) Refresh(context.Context) (LibraryChange, error) {
	f.refreshed++
	return f.change, nil
}
func (f *fakeFolder) Changed(context.Context) bool { return true }
func (f *fakeFolder) Preview(context.Context) (string, []string, error) {
	return "3 songs would move", []string{"a → b"}, nil
}
func (f *fakeFolder) Undo(context.Context) (LibraryChange, error) {
	f.undone++
	return f.change, nil
}

func folderModel(t *testing.T, change LibraryChange) (*Model, *fakeFolder) {
	t.Helper()
	m := newModel(nil)
	m.cfg = &config.Config{}
	if err := m.cfg.Save(filepath.Join(t.TempDir(), "config.json")); err != nil {
		t.Fatal(err)
	}
	f := &fakeFolder{change: change}
	m.folder = f
	return m, f
}

func TestRefreshKey(t *testing.T) {
	m, f := folderModel(t, LibraryChange{Added: 2, Removed: 1})
	m.mode = modeSearch // works while typing too
	cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyF5})
	if cmd == nil || m.handleKey(tea.KeyPressMsg{Code: tea.KeyF5}) != nil {
		t.Fatal("want one refresh at a time")
	}
	m.Update(cmd())
	if f.refreshed != 1 || m.refreshing || !strings.Contains(m.errMsg, "2 added, 1 removed") {
		t.Fatalf("calls %d, refreshing %v, message %q", f.refreshed, m.refreshing, m.errMsg)
	}
}

func TestOrganizeCommand(t *testing.T) {
	now := provider.Track{ID: "local:/m/Ann/Hits/a.flac", Title: "A"}
	m, f := folderModel(t, LibraryChange{Moved: map[string]provider.Track{"local:/m/a.flac": now}})
	m.queueTracks = []provider.Track{{ID: "local:/m/a.flac", Title: "A", Container: provider.Container{ID: "x"}}, {ID: "ytm:1"}}
	m.queueIDs = []string{"local:/m/a.flac", "ytm:1"}

	m.Update(m.executeCommand("organize")())
	if f.refreshed != 0 || m.cfg.GetOrganize() || !strings.Contains(m.errMsg, "3 songs would move") {
		t.Fatalf("the preview must change nothing; message %q", m.errMsg)
	}
	m.Update(m.executeCommand("organize on")())
	if f.refreshed != 1 || !m.cfg.GetOrganize() || !strings.Contains(m.errMsg, "1 moved") {
		t.Fatalf("organize on: %d refreshes, message %q", f.refreshed, m.errMsg)
	}
	if m.queueIDs[0] != now.ID || m.queueTracks[0].ID != now.ID || m.queueTracks[0].Container.ID != "x" || m.queueIDs[1] != "ytm:1" {
		t.Fatalf("the queue does not follow the moved file: %v %+v", m.queueIDs, m.queueTracks)
	}
	m.Update(m.executeCommand("organize undo")())
	if f.undone != 1 || m.cfg.GetOrganize() {
		t.Fatal("undo must also turn organizing off, or the files would move again")
	}
}

func TestAutomaticRefreshIsQuiet(t *testing.T) {
	m, f := folderModel(t, LibraryChange{})
	m.errMsg = ""
	if m.folderChecked(folderCheckedMsg{changed: true}) == nil || !m.refreshing {
		t.Fatal("new files must start a refresh")
	}
	m.folderChecked(folderCheckedMsg{changed: true}) // must not start a second one
	m.Update(libraryRefreshedMsg{auto: true})
	if m.errMsg != "" || m.refreshing || f.refreshed != 0 {
		t.Fatalf("message %q, refreshing %v", m.errMsg, m.refreshing)
	}
}

func TestCheatsheetKey(t *testing.T) {
	m, _ := folderModel(t, LibraryChange{})
	m.handleKey(tea.KeyPressMsg{Code: '?', Text: "?"})
	if m.activePanel < 0 || m.panels[m.activePanel] != m.keysP {
		t.Fatal("? must open the cheatsheet")
	}
	m.activePanel = -1
	m.executeCommand("about")
	if m.panels[m.activePanel] != m.aboutP {
		t.Fatal(":about must still work")
	}
}

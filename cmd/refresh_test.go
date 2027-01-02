package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/provider"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
)

type libraryRecorder struct{ tracks []provider.Track }

func (l *libraryRecorder) UpdateLibrary(t []provider.Track) { l.tracks = t }

func TestRefreshFilesFindsNewAndRemovedFiles(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	write := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	gone := write("gone.mp3")
	write("kept.mp3")
	files, err := localProvider.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	write("new1.mp3")
	write("new2.mp3")

	plyr := &libraryRecorder{}
	refresh := refreshFiles(files, plyr)
	change, err := refresh(t.Context())
	if err != nil || change.Added != 2 || change.Removed != 1 || len(plyr.tracks) != 3 {
		t.Fatalf("change %+v, %d tracks for the player, %v", change, len(plyr.tracks), err)
	}
	if change, err = refresh(t.Context()); err != nil || change.Added != 0 || change.Removed != 0 {
		t.Fatalf("second refresh: %+v, %v", change, err)
	}
}

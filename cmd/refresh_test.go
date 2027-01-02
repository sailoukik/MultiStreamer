package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
)

type libraryRecorder struct{ tracks []provider.Track }

func (l *libraryRecorder) UpdateLibrary(t []provider.Track, _ map[string]provider.Track) {
	l.tracks = t
}
func (l *libraryRecorder) GetState() (*player.State, error) { return &player.State{}, nil }

func TestRefreshFindsNewAndRemovedFiles(t *testing.T) {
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

	cfg := &config.Config{}
	if err := cfg.Save(filepath.Join(t.TempDir(), "config.json")); err != nil {
		t.Fatal(err)
	}
	plyr := &libraryRecorder{}
	folder := newMusicFolder(files, plyr, cfg)
	change, err := folder.Refresh(t.Context())
	if err != nil || change.Added != 2 || change.Removed != 1 || len(plyr.tracks) != 3 || len(change.Moved) != 0 {
		t.Fatalf("change %+v, %d tracks for the player, %v", change, len(plyr.tracks), err)
	}
	if folder.Changed(t.Context()) {
		t.Error("nothing changed since")
	}
	write("new3.mp3")
	if !folder.Changed(t.Context()) {
		t.Error("the new file was missed")
	}
}

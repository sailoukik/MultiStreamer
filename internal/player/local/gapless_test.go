//go:build linux || (windows && cgo)

package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func gaplessPlayer(t *testing.T) (*Player, *fakeGST, []string) {
	t.Helper()
	dir := t.TempDir()
	tracks := make([]provider.Track, 4)
	ids := make([]string, 4)
	for i, n := range []string{"a", "b", "c", "d"} {
		f := filepath.Join(dir, n+".flac")
		if err := os.WriteFile(f, []byte("fLaC"), 0o600); err != nil {
			t.Fatal(err)
		}
		tracks[i] = provider.Track{ID: "local:" + f, Title: n}
		ids[i] = tracks[i].ID
	}
	fg := &fakeGST{}
	p := newWithEngine(fg)
	t.Cleanup(func() { _ = p.Close() })
	p.LoadTracks(tracks)
	if err := p.SetQueue(ids[:3]); err != nil {
		t.Fatal(err)
	}
	return p, fg, ids
}

func wantStaged(t *testing.T, fg *fakeGST, id string) {
	t.Helper()
	want := ""
	if id != "" {
		var err error
		if want, err = trackURI(provider.Track{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if fg.next != want {
		t.Fatalf("staged %q, want %q", fg.next, want)
	}
}

func wantPlaying(t *testing.T, p *Player, id string) {
	t.Helper()
	st, _ := p.GetState()
	if st.Track == nil || st.Track.ID != id || !st.Playing {
		t.Fatalf("state = %+v, want playing %s", st, id)
	}
}

func TestStagedTrackFollowsQueueEdits(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	wantStaged(t, fg, ids[1])
	_ = p.RemoveFromQueue(1)
	wantStaged(t, fg, ids[2])
	_ = p.RemoveFromQueue(1)
	wantStaged(t, fg, "")
	_ = p.AppendQueue(ids[3:])
	wantStaged(t, fg, ids[3])
	_ = p.SetRepeat(player.RepeatModeOne)
	wantStaged(t, fg, ids[0])
}

func TestGaplessAdvanceUpdatesStateWithoutReloading(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	p.onStreamStart(fg.next)
	wantPlaying(t, p, ids[1])
	wantStaged(t, fg, ids[2])
	p.onStreamStart(fg.next)
	wantPlaying(t, p, ids[2])
	wantStaged(t, fg, "")
	if len(fg.uris) != 1 {
		t.Fatalf("PlayURI called %d times, want 1", len(fg.uris))
	}
}

func TestQueueEditAfterCommitPlaysTheRightTrack(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	committed := fg.next
	_ = p.RemoveFromQueue(1)
	p.onStreamStart(committed)
	wantPlaying(t, p, ids[2])
	if len(fg.uris) != 2 {
		t.Fatalf("PlayURI called %d times, want 2", len(fg.uris))
	}
}

func TestQueueEmptiedAfterCommitStops(t *testing.T) {
	p, fg, _ := gaplessPlayer(t)
	committed := fg.next
	_ = p.RemoveFromQueue(2)
	_ = p.RemoveFromQueue(1)
	p.onStreamStart(committed)
	if st, _ := p.GetState(); st.Playing || fg.stopped != 1 {
		t.Fatalf("playing=%v stopped=%d, want stopped once", st.Playing, fg.stopped)
	}
}

func TestStaleStreamStartIsIgnored(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	stale := fg.next
	_ = p.SetPlaylist("", 2)
	p.onStreamStart(stale)
	wantPlaying(t, p, ids[2])
}

func TestPlayAfterStopReloadsCurrentTrack(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	_ = p.Stop()
	_ = p.Play()
	wantPlaying(t, p, ids[0])
	if len(fg.uris) != 2 || fg.uris[0] != fg.uris[1] {
		t.Fatalf("PlayURI calls = %v, want the first track twice", fg.uris)
	}
}

//go:build linux || (windows && cgo)

package local

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func TestQueueMixesLocalAndStreamedTracks(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	const base = "http://127.0.0.1:1/"
	p.AddSource("srv:", func(t provider.Track) (string, error) {
		if t.ID == "srv:gone" {
			return "", errors.New("not on the server")
		}
		return base + t.Title, nil
	})
	p.SetLookup(func(id string) (provider.Track, bool) {
		return provider.Track{ID: id, Title: id[4:]}, id != "srv:unknown"
	})
	if err := p.SetQueue([]string{ids[0], "srv:unknown", "srv:x", ids[1], "srv:gone"}); err != nil {
		t.Fatal(err)
	}
	if len(p.Queue()) != 4 {
		t.Fatalf("queue = %v, want the unknown track left out", p.Queue())
	}
	if fg.next != base+"x" {
		t.Fatalf("staged %q, want the streamed track", fg.next)
	}
	p.onStreamStart(fg.next)
	wantPlaying(t, p, "srv:x")
	wantStaged(t, fg, ids[1])
	p.onStreamStart(fg.next)
	wantStaged(t, fg, "") // cannot be resolved, so it is reported when reached
	_ = p.Next()
	if st, _ := p.GetState(); st.Playing || st.Error != "not on the server" {
		t.Fatalf("state = %+v", st)
	}
}

func shuffleQueue(n int) []provider.Track {
	q := make([]provider.Track, n)
	for i := range q {
		q[i].ID = strconv.Itoa(i)
	}
	return q
}

func TestShufflePlaysEachTrackOncePerPass(t *testing.T) {
	q := shuffleQueue(20)
	var s shuffler
	idx := 7
	for pass := range 3 {
		seen := map[int]bool{idx: true}
		for range len(q) - 1 {
			next, ok := s.next(q, idx, true)
			if again, _ := s.next(q, idx, true); !ok || again != next {
				t.Fatalf("pick changed from %d to %d (ok=%v)", next, again, ok)
			}
			if seen[next] {
				t.Fatalf("pass %d repeated track %d", pass, next)
			}
			seen[next], idx = true, next
		}
		next, ok := s.next(q, idx, true)
		if !ok || next == idx {
			t.Fatalf("new pass started with %d after %d (ok=%v)", next, idx, ok)
		}
		if _, ok := s.next(q, idx, false); ok {
			t.Fatal("shuffle went on after the last track with repeat off")
		}
		idx, _ = s.next(q, idx, true)
	}
}

func TestShuffleHandlesQueueChanges(t *testing.T) {
	q := shuffleQueue(3)
	var s shuffler
	pick, _ := s.next(q, 0, false)
	q = append(q[:pick:pick], q[pick+1:]...) // remove the chosen track
	next, ok := s.next(q, 0, false)
	if !ok || next != 1 {
		t.Fatalf("next = %d, %v, want the remaining track", next, ok)
	}
	if _, ok := s.next(q, 1, false); ok {
		t.Fatal("want the end of the queue")
	}
	q = append(q, provider.Track{ID: "new"})
	if next, ok := s.next(q, 1, false); !ok || next != 2 {
		t.Fatalf("next = %d, %v, want the added track", next, ok)
	}
	same := []provider.Track{{ID: "a"}, {ID: "a"}}
	var d shuffler
	if next, ok := d.next(same, 0, true); !ok || next != 1 {
		t.Fatalf("duplicates: next = %d, %v", next, ok)
	}
}

func TestShuffleIsUsedByThePlayer(t *testing.T) {
	p, fg, ids := gaplessPlayer(t)
	_ = p.SetShuffle(true)
	seen := map[string]bool{ids[0]: true}
	for range 2 {
		p.onStreamStart(fg.next)
		st, _ := p.GetState()
		seen[st.Track.ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("played %v, want all three tracks", seen)
	}
	wantStaged(t, fg, "")
	_ = p.SetRepeat(player.RepeatModeAll)
	if fg.next == "" {
		t.Fatal("repeat all did not stage another pass")
	}
}

func TestUnavailableStreamedTracksAreSkipped(t *testing.T) {
	p, _, ids := gaplessPlayer(t)
	bad := map[string]bool{ids[1]: true}
	p.SetFailureReason(func(tr provider.Track) error {
		if bad[tr.ID] {
			return errors.New("not available")
		}
		return nil
	})
	states := p.Subscribe()
	// The engine fails on the next track while the first one is still current.
	p.onEngineError(errors.New("gst: Not Found"))
	wantPlaying(t, p, ids[1])
	p.onEngineError(errors.New("gst: Not Found"))
	wantPlaying(t, p, ids[2])
	for deadline := time.After(5 * time.Second); ; {
		select {
		case s := <-states:
			if !strings.Contains(s.Error, "not available") {
				continue
			}
		case <-deadline:
			t.Fatal("the reason was not shown")
		}
		break
	}
	// An error without a known reason does not skip.
	p.onEngineError(errors.New("gst: device lost"))
	wantPlaying(t, p, ids[2])
	if st, _ := p.GetState(); !strings.Contains(st.Error, "device lost") {
		t.Errorf("error = %q", st.Error)
	}
}

func TestSkippingStopsWhenNothingPlays(t *testing.T) {
	p, fg, _ := gaplessPlayer(t)
	p.SetFailureReason(func(provider.Track) error { return errors.New("not available") })
	_ = p.SetRepeat(player.RepeatModeAll)
	for range 20 {
		p.onEngineError(errors.New("gst: Not Found"))
	}
	if n := len(fg.uris); n > 1+maxSkips {
		t.Errorf("tried %d tracks", n)
	}
}

func TestUpdateLibraryFollowsMovedFiles(t *testing.T) {
	p := newWithEngine(&fakeGST{})
	t.Cleanup(func() { _ = p.Close() })
	p.LoadTracks([]provider.Track{{ID: "local:/a"}, {ID: "local:/b"}})
	now := provider.Track{ID: "local:/x/b"}
	p.UpdateLibrary([]provider.Track{{ID: "local:/a"}, now}, map[string]provider.Track{"local:/b": now})
	if q := p.Queue(); len(q) != 2 || q[0].ID != "local:/a" || q[1].ID != now.ID {
		t.Fatalf("queue = %+v", q)
	}
}

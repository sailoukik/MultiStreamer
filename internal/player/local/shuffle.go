//go:build linux || (windows && cgo)

package local

import (
	"math/rand"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// shuffler picks a random order without reordering the queue: every track plays
// once per pass. The zero value starts a new pass.
type shuffler struct {
	played  map[string]bool
	current string
	pick    string // chosen next track, kept so the engine can stage it
	newPass bool   // pick starts another repeat-all pass
}

// next returns the index to play after queue[idx], or false at the end of the
// last pass. The queue must have at least two entries.
func (s *shuffler) next(queue []provider.Track, idx int, repeat bool) (int, bool) {
	if s.played == nil {
		s.played = make(map[string]bool)
	}
	if cur := queue[idx].ID; cur != s.current {
		if s.newPass {
			clear(s.played)
		}
		s.current, s.pick, s.newPass = cur, "", false
		s.played[cur] = true
	}
	if s.newPass && !repeat {
		s.pick, s.newPass = "", false
	}
	var fresh, others []int
	for i, t := range queue {
		if !s.played[t.ID] {
			if s.newPass { // a track was added after this pass ended
				s.pick, s.newPass = "", false
			}
			fresh = append(fresh, i)
		}
		if t.ID == s.pick {
			return i, true
		}
		if t.ID != s.current {
			others = append(others, i)
		}
	}
	from := fresh
	if len(from) == 0 {
		if !repeat {
			return 0, false
		}
		if len(others) == 0 { // the same track queued several times
			return (idx + 1) % len(queue), true
		}
		from, s.newPass = others, true
	}
	i := from[rand.Intn(len(from))] //nolint:gosec // music order needs no secure randomness
	s.pick = queue[i].ID
	return i, true
}

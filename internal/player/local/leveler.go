//go:build linux || (windows && cgo)

package local

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/sailoukik/MultiStreamer/internal/player/gst"
)

// levelAhead is how many queued tracks are measured in advance.
const levelAhead = 50

// levelEntry is the cached result for one file. Measured is false when the file
// needs no gain of ours, because it has tags or is silent.
type levelEntry struct {
	Size     int64   `json:"size"`
	ModNano  int64   `json:"mod_nano"`
	Measured bool    `json:"measured"`
	Gain     float64 `json:"gain"`
	Peak     float64 `json:"peak"`
}

// leveler measures the loudness of untagged local files in the background, one
// at a time, and remembers the results on disk.
type leveler struct {
	measure func(ctx context.Context, uri string) (gain, peak float64, ok bool, err error)
	apply   func(uri string, gain, peak float64)
	path    string // cache file; empty keeps results in memory

	mu   sync.Mutex
	todo []string
	wake chan struct{}
	stop context.CancelFunc
	done chan struct{}

	// Owned by the worker.
	cache map[string]levelEntry
	seen  map[string]levelEntry // files already handled in this run
	dirty bool
}

func levelCachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "multistreamer", "loudness.json")
}

func newLeveler(path string, measure func(context.Context, string) (float64, float64, bool, error), apply func(string, float64, float64)) *leveler {
	ctx, cancel := context.WithCancel(context.Background())
	l := &leveler{
		measure: measure, apply: apply, path: path,
		wake: make(chan struct{}, 1), stop: cancel, done: make(chan struct{}),
		seen: make(map[string]levelEntry),
	}
	go l.run(ctx)
	return l
}

// Want replaces the files waiting to be measured, most urgent first.
func (l *leveler) Want(uris []string) {
	l.mu.Lock()
	l.todo = uris
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *leveler) Close() {
	l.stop()
	<-l.done
}

func (l *leveler) run(ctx context.Context) {
	defer close(l.done)
	defer l.save()
	for {
		l.mu.Lock()
		uri := ""
		if len(l.todo) > 0 {
			uri, l.todo = l.todo[0], l.todo[1:]
		}
		l.mu.Unlock()
		if uri != "" && ctx.Err() == nil {
			l.handle(ctx, uri)
			continue
		}
		l.save()
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}
	}
}

func (l *leveler) handle(ctx context.Context, uri string) {
	path, ok := gst.FilePath(uri)
	if !ok {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	e := levelEntry{Size: info.Size(), ModNano: info.ModTime().UnixNano()}
	same := func(o levelEntry) bool { return o.Size == e.Size && o.ModNano == e.ModNano }
	if old, ok := l.seen[path]; ok && same(old) {
		return
	}
	if l.cache == nil {
		l.load()
	}
	if old, ok := l.cache[path]; ok && same(old) {
		e = old
	} else {
		gain, peak, ok, err := l.measure(ctx, uri)
		if ctx.Err() != nil {
			return
		}
		if err == nil { // a failure is tried again next time multistreamer runs
			e.Measured, e.Gain, e.Peak = ok, gain, peak
			if !ok {
				e.Gain, e.Peak = 0, 0
			}
			l.cache[path] = e
			l.dirty = true
		}
	}
	l.seen[path] = e
	if e.Measured {
		l.apply(uri, e.Gain, e.Peak)
	}
}

func (l *leveler) load() {
	l.cache = make(map[string]levelEntry)
	if l.path == "" {
		return
	}
	if b, err := os.ReadFile(l.path); err == nil {
		if json.Unmarshal(b, &l.cache) != nil || l.cache == nil {
			l.cache = make(map[string]levelEntry)
		}
	}
}

// save writes the cache through a temporary file, so a crash cannot damage it.
func (l *leveler) save() {
	if !l.dirty || l.path == "" {
		return
	}
	l.dirty = false
	b, err := json.Marshal(l.cache)
	if err != nil || os.MkdirAll(filepath.Dir(l.path), 0o700) != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(l.path), "loudness-*.tmp")
	if err != nil {
		return
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr != nil || cerr != nil || os.Rename(f.Name(), l.path) != nil {
		_ = os.Remove(f.Name())
	}
}

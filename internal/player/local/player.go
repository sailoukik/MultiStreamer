//go:build linux

// Package local provides a Player backed by GStreamer for local audio files.
// It plays file:// URIs directly so no DRM, no WebView, no credentials needed.
package local

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/audioquality"
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/player/gst"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// gstEngine is the minimal GStreamer backend surface required by Player.
type gstEngine interface {
	PlayURI(string)
	Play()
	Pause()
	Stop()
	Seek(time.Duration)
	SetVolume(float64)
	SetEqualizer([]float64)
	SetReplayGain(int)
	SetSpectrum(bool)
	Spectrum(int) []float64
	SetNextURI(string)
	SetLoudness(uri string, gain, peak float64)
	Position() time.Duration
	Destroy()
}

// Player implements player.Player for local audio files using GStreamer.
type Player struct {
	gst       gstEngine
	mu        sync.RWMutex
	state     player.State
	bcast     player.Broadcast
	closed    bool
	queue     []provider.Track
	allTracks []provider.Track
	idx       int
	ended     bool
	stopped   bool
	// staged maps the URIs handed to the engine since the last track change to
	// their track IDs. Once the engine commits to a URI it cannot be recalled,
	// so onStreamStart uses this to spot a queue edit that came too late.
	staged     map[string]string
	shuffle    shuffler
	lookup     func(id string) (provider.Track, bool)
	resolvers  map[string]Resolver
	stageMu    sync.Mutex // orders PlayURI and SetNextURI; taken before mu
	done       chan struct{}
	pollWakeCh chan struct{}
	closeOnce  sync.Once
	crossfade  time.Duration // guarded by mu
	leveler    *leveler      // nil in tests without one
	leveling   bool          // guarded by mu
	failure    func(provider.Track) error
	skips      int // failed tracks skipped in a row; guarded by mu

	outMu       sync.Mutex // held while the output changes; taken before stageMu
	exclusive   alsaCard   // the card in direct use; guarded by mu
	releaseCard func()     // guarded by outMu
	reserve     func(number int) (release func(), err error)
}

// fadeStager is implemented by engines that can crossfade.
type fadeStager interface {
	StageFade(uri string, d time.Duration)
	EnableFades(on bool)
}

// Resolver returns the URI to play for a track: a file:// URI, or a loopback
// http:// URI for a stream served by this process.
type Resolver = func(provider.Track) (string, error)

// AddSource lets the player play tracks whose ID starts with prefix. Call it
// before playback starts.
func (p *Player) AddSource(prefix string, r Resolver) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.resolvers == nil {
		p.resolvers = make(map[string]Resolver)
	}
	p.resolvers[prefix] = r
}

// maxSkips stops a queue in which nothing can be played.
const maxSkips = 5

// SetFailureReason tells the player how to learn why a streamed track could not
// be fetched. Such tracks are skipped. Call it before playback starts.
func (p *Player) SetFailureReason(fn func(provider.Track) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failure = fn
}

func (p *Player) onEngineError(e error) {
	p.mu.Lock()
	skip := false
	if p.failure != nil && p.state.Track != nil {
		// The engine may have failed on the track it was about to start.
		candidates := []provider.Track{*p.state.Track}
		if idx, ok := p.nextIdxLocked(); ok {
			candidates = append(candidates, p.queue[idx])
		}
		for _, t := range candidates {
			if reason := p.failure(t); reason != nil {
				e = fmt.Errorf("%s: %w", t.Title, reason)
				p.skips++
				// Repeating one track would only fail again.
				skip = p.skips <= maxSkips && p.state.RepeatMode != player.RepeatModeOne
				break
			}
		}
	}
	p.state.Error = provider.Clean(e.Error())
	s := p.state
	p.mu.Unlock()
	p.broadcast(s)
	if skip {
		_ = p.Next()
	}
}

// SetLookup sets how to find queued IDs that LoadTracks did not include, such
// as search results from a streaming source.
func (p *Player) SetLookup(fn func(id string) (provider.Track, bool)) {
	p.mu.Lock()
	p.lookup = fn
	p.mu.Unlock()
}

// resolve returns the URI for a track from any source.
func (p *Player) resolve(t provider.Track) (string, error) {
	p.mu.RLock()
	var r Resolver
	for prefix, fn := range p.resolvers {
		if strings.HasPrefix(t.ID, prefix) {
			r = fn
			break
		}
	}
	p.mu.RUnlock()
	if r != nil {
		return r(t)
	}
	return trackURI(t)
}

func newWithEngine(engine gstEngine) *Player {
	p := &Player{
		gst:        engine,
		state:      player.State{Volume: 1},
		done:       make(chan struct{}),
		pollWakeCh: make(chan struct{}, 1),
		reserve:    reserveCard,
	}
	go p.pollState()
	return p
}

// New creates a local Player backed by a GStreamer pipeline.
func New(_ func(string)) (*Player, error) {
	var p *Player // set before anything plays, so before any callback
	engine, err := newCrossfader(func(h engineHooks) (fadeEngine, error) {
		e, err := gst.New()
		if err != nil {
			return nil, err
		}
		e.OnEOS(h.eos)
		e.OnStreamStart(h.streamStart)
		e.OnError(h.err)
		return e, nil
	}, engineHooks{
		eos:         func() { _ = p.Next() },
		streamStart: func(uri string) { p.onStreamStart(uri) },
		err:         func(e error) { p.onEngineError(e) },
	})
	if err != nil {
		return nil, fmt.Errorf("local player: %w", err)
	}
	p = newWithEngine(engine)
	p.leveler = newLeveler(levelCachePath(), gst.MeasureLoudness, engine.SetLoudness)
	return p, nil
}

func (p *Player) signalPoll() {
	if p.pollWakeCh == nil {
		return
	}
	select {
	case p.pollWakeCh <- struct{}{}:
	default:
	}
}

func (p *Player) broadcast(s player.State) {
	p.mu.RLock()
	closed := p.closed
	p.mu.RUnlock()
	if closed {
		return
	}
	p.signalPoll()
	p.bcast.Send(s)
}

func (p *Player) currentState() player.State {
	p.mu.RLock()
	s := p.state
	p.mu.RUnlock()
	s.Position = p.gst.Position()
	return s
}

func (p *Player) playTrack(t provider.Track) {
	uri, err := p.resolve(t)
	if err != nil {
		p.mu.Lock()
		p.state.Track = nil
		p.state.Playing = false
		p.state.Position = 0
		p.state.Error = provider.Clean(err.Error())
		s := p.state
		p.mu.Unlock()
		p.broadcast(s)
		return
	}
	p.stageMu.Lock()
	p.gst.PlayURI(uri)
	p.mu.Lock()
	p.staged = nil
	p.ended = false
	p.stopped = false
	p.state.Error = ""
	p.state.Track = &t
	p.state.Playing = true
	p.state.Position = 0
	s := p.state
	p.mu.Unlock()
	p.stageMu.Unlock()
	p.broadcast(s)
	p.stageNext()
}

// trackURI validates a local track's path and returns its file URI.
func trackURI(t provider.Track) (string, error) {
	rawPath, ok := strings.CutPrefix(t.ID, "local:")
	if !ok || rawPath == "" {
		return "", fmt.Errorf("local player: invalid track ID %q", provider.Clean(t.ID))
	}
	cleanPath, err := VerifyRegularAudioPath(rawPath)
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(cleanPath)}).String(), nil
}

// nextIdxLocked returns the index that follows the current track when it plays
// to its end. The answer is stable until the queue, track or mode changes. The
// caller holds mu for writing.
func (p *Player) nextIdxLocked() (int, bool) {
	n := len(p.queue)
	switch {
	case n == 0 || p.idx < 0 || p.idx >= n:
		return 0, false
	case p.state.RepeatMode == player.RepeatModeOne:
		return p.idx, true
	case p.state.ShuffleMode && n > 1:
		return p.shuffle.next(p.queue, p.idx, p.state.RepeatMode == player.RepeatModeAll)
	case p.idx+1 < n:
		return p.idx + 1, true
	default:
		return 0, p.state.RepeatMode == player.RepeatModeAll
	}
}

// stageNext hands the engine the track to continue with gaplessly. Call it
// after anything that can change which track comes next. A track that cannot be
// opened is not staged; it is then reported by the normal end-of-track path.
func (p *Player) stageNext() {
	p.stageMu.Lock()
	defer p.stageMu.Unlock()
	p.mu.Lock()
	idx, ok := p.nextIdxLocked()
	ok = ok && p.state.Track != nil && !p.ended && !p.stopped && !p.closed
	var t provider.Track
	var fade time.Duration
	if ok {
		t = p.queue[idx]
		if p.exclusive.id == "" {
			fade = fadeFor(p.crossfade, *p.state.Track, t)
		}
	}
	p.mu.Unlock()
	uri := ""
	if ok {
		if u, err := p.resolve(t); err == nil {
			uri = u
			p.mu.Lock()
			if p.staged == nil {
				p.staged = make(map[string]string)
			}
			p.staged[uri] = t.ID
			p.mu.Unlock()
		}
	}
	if f, ok := p.gst.(fadeStager); ok {
		if uri != "" && fade > 0 {
			p.gst.SetNextURI("")
			f.StageFade(uri, fade)
			p.levelQueue(uri)
			return
		}
		f.StageFade("", 0)
	}
	p.gst.SetNextURI(uri)
	p.levelQueue(uri)
}

// levelQueue has the staged track and those after it measured, if ReplayGain is
// on. The current one is last: its gain only counts the next time it is played.
func (p *Player) levelQueue(staged string) {
	p.mu.RLock()
	if !p.leveling || p.leveler == nil {
		p.mu.RUnlock()
		return
	}
	var tracks []provider.Track
	if p.idx >= 0 && p.idx < len(p.queue) {
		end := min(len(p.queue), p.idx+1+levelAhead)
		tracks = append(tracks, p.queue[p.idx+1:end]...)
		tracks = append(tracks, p.queue[p.idx])
	}
	p.mu.RUnlock()
	var uris []string
	if staged != "" {
		uris = append(uris, staged)
	}
	for _, t := range tracks {
		if !strings.HasPrefix(t.ID, "local:") {
			continue // measuring a remote track would download it a second time
		}
		if uri, err := trackURI(t); err == nil {
			uris = append(uris, uri)
		}
	}
	p.leveler.Want(uris)
}

// SetCrossfade implements player.Crossfader.
func (p *Player) SetCrossfade(d time.Duration) error {
	f, ok := p.gst.(fadeStager)
	if !ok {
		return fmt.Errorf("local player: crossfade is not available")
	}
	p.mu.Lock()
	p.crossfade = max(0, d)
	fades := d > 0 && p.exclusive.id == ""
	p.mu.Unlock()
	f.EnableFades(fades)
	p.stageNext()
	return nil
}

// onStreamStart follows the engine onto the track it moved to gaplessly.
func (p *Player) onStreamStart(uri string) {
	p.mu.Lock()
	id, ok := p.staged[uri]
	if !ok {
		p.mu.Unlock()
		return // left over from before a manual track change
	}
	idx, more := p.nextIdxLocked()
	if !more {
		// The rest of the queue was removed after the engine had committed.
		p.ended = true
		p.state.Playing = false
		p.state.Position = 0
		s := p.state
		p.mu.Unlock()
		p.gst.Stop()
		p.broadcast(s)
		return
	}
	p.idx = idx
	t := p.queue[idx]
	if t.ID != id {
		// The queue changed after the engine had committed.
		p.mu.Unlock()
		p.playTrack(t)
		return
	}
	p.staged = nil
	p.state.Error = ""
	p.state.Track = &t
	p.state.Position = 0
	s := p.state
	p.mu.Unlock()
	p.broadcast(s)
	p.stageNext()
}

func (p *Player) Play() error {
	p.mu.Lock()
	if p.stopped && p.idx >= 0 && p.idx < len(p.queue) {
		// Stop released the stream, and the engine may already have been
		// pointed at the next track, so load the current one again.
		t := p.queue[p.idx]
		p.mu.Unlock()
		p.playTrack(t)
		return nil
	}
	if (p.ended || p.state.Track == nil) && len(p.queue) > 0 {
		if p.ended || p.idx < 0 || p.idx >= len(p.queue) {
			p.idx = 0
			p.shuffle = shuffler{}
		}
		p.ended = false
		t := p.queue[p.idx]
		p.mu.Unlock()
		p.playTrack(t)
		return nil
	}
	p.state.Playing = true
	s := p.state
	p.mu.Unlock()
	p.gst.Play()
	p.broadcast(s)
	return nil
}

func (p *Player) Pause() error {
	p.gst.Pause()
	p.mu.Lock()
	p.state.Playing = false
	s := p.state
	p.mu.Unlock()
	p.broadcast(s)
	return nil
}

func (p *Player) Stop() error {
	p.gst.Stop()
	p.mu.Lock()
	p.stopped = true
	p.state.Playing = false
	s := p.state
	p.mu.Unlock()
	p.broadcast(s)
	return nil
}

func (p *Player) Next() error {
	p.mu.Lock()
	if len(p.queue) == 0 {
		p.mu.Unlock()
		return nil
	}
	if p.idx < 0 || p.idx >= len(p.queue) {
		p.idx = 0
	}
	idx, ok := p.nextIdxLocked()
	if !ok {
		p.ended = true
		p.state.Playing = false
		p.state.Position = 0
		s := p.state
		p.mu.Unlock()
		p.gst.Stop()
		p.broadcast(s)
		return nil
	}
	p.idx = idx
	t := p.queue[p.idx]
	p.mu.Unlock()
	p.playTrack(t)
	return nil
}

func (p *Player) Previous() error {
	p.mu.RLock()
	empty := len(p.queue) == 0
	p.mu.RUnlock()
	if empty {
		return nil
	}
	if p.gst.Position() > 3*time.Second {
		p.gst.Seek(0)
		return nil
	}
	p.mu.Lock()
	if len(p.queue) == 0 {
		p.mu.Unlock()
		return nil
	}
	if p.idx <= 0 || p.idx >= len(p.queue) {
		p.idx = len(p.queue) - 1
	} else {
		p.idx--
	}
	t := p.queue[p.idx]
	p.mu.Unlock()
	p.playTrack(t)
	return nil
}

func (p *Player) Seek(pos time.Duration) error {
	p.gst.Seek(pos)
	return nil
}

func (p *Player) SetVolume(v float64) error {
	p.gst.SetVolume(v)
	p.mu.Lock()
	p.state.Volume = v
	p.mu.Unlock()
	p.broadcast(p.currentState()) // with the position, or the time shown jumps
	return nil
}

func (p *Player) SetAudioBitrate(kbps int) error {
	if err := audioquality.Validate(kbps); err != nil {
		return err
	}
	return player.ErrAudioBitrateSavedPreferenceOnly
}

func (p *Player) SetQueue(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	p.mu.Lock()
	newQueue := p.tracksForIDsLocked(ids)
	if len(newQueue) == 0 {
		p.mu.Unlock()
		return nil
	}
	p.queue = newQueue
	p.idx = 0
	p.shuffle = shuffler{}
	t := p.queue[0]
	p.mu.Unlock()
	p.playTrack(t)
	return nil
}

func (p *Player) SetPlaylist(_ string, startIdx int) error {
	p.mu.Lock()
	if len(p.queue) == 0 {
		p.mu.Unlock()
		return nil
	}
	if startIdx >= 0 && startIdx < len(p.queue) {
		p.idx = startIdx
	} else {
		p.idx = 0
	}
	t := p.queue[p.idx]
	p.mu.Unlock()
	p.playTrack(t)
	return nil
}

func (p *Player) AppendQueue(ids []string) error {
	p.mu.Lock()
	extra := p.tracksForIDsLocked(ids)
	if len(extra) == 0 {
		p.mu.Unlock()
		return nil
	}
	wasEmpty := len(p.queue) == 0
	wasEnded := p.ended && !p.state.Playing
	firstNewIdx := len(p.queue)
	p.queue = append(p.queue, extra...)
	if wasEmpty {
		p.idx = 0
		p.ended = false
	} else if wasEnded {
		p.idx = firstNewIdx
		p.ended = false
	}
	t := extra[0]
	p.mu.Unlock()
	if wasEmpty || wasEnded {
		p.playTrack(t)
	} else {
		p.stageNext()
	}
	return nil
}

func (p *Player) SetRepeat(mode int) error {
	p.mu.Lock()
	p.state.RepeatMode = mode
	p.mu.Unlock()
	p.stageNext()
	return nil
}

func (p *Player) SetShuffle(on bool) error {
	p.mu.Lock()
	p.state.ShuffleMode = on
	p.shuffle = shuffler{}
	p.mu.Unlock()
	p.stageNext()
	return nil
}

func (p *Player) SetEqualizer(bands []player.EQBand) error {
	if p.gst != nil {
		gains := make([]float64, len(bands))
		for i, b := range bands {
			gains[i] = b.Gain
		}
		p.gst.SetEqualizer(gains)
	}
	return nil
}

// SetSpectrum implements player.Visualizer.
func (p *Player) SetSpectrum(on bool) { p.gst.SetSpectrum(on) }

// Spectrum implements player.Visualizer.
func (p *Player) Spectrum(n int) []float64 { return p.gst.Spectrum(n) }

// SetReplayGain implements player.ReplayGainer.
func (p *Player) SetReplayGain(mode string) error {
	switch mode {
	case player.ReplayGainTrack:
		p.gst.SetReplayGain(gst.ReplayGainTrack)
	case player.ReplayGainAlbum:
		p.gst.SetReplayGain(gst.ReplayGainAlbum)
	default:
		p.gst.SetReplayGain(gst.ReplayGainOff)
	}
	p.mu.Lock()
	p.leveling = mode == player.ReplayGainTrack || mode == player.ReplayGainAlbum
	p.mu.Unlock()
	p.stageNext()
	return nil
}

func (p *Player) RemoveFromQueue(idx int) error {
	p.mu.Lock()
	var stopPlayback bool
	if idx >= 0 && idx < len(p.queue) {
		p.queue = append(p.queue[:idx], p.queue[idx+1:]...)
		switch {
		case idx == p.idx:
			p.state.Track = nil
			p.state.Playing = false
			p.state.Position = 0
			if len(p.queue) == 0 || p.idx >= len(p.queue) {
				p.idx = 0
			}
			stopPlayback = true
		case idx < p.idx:
			p.idx--
		}
	}
	s := p.state
	p.mu.Unlock()
	if stopPlayback {
		p.gst.Stop()
	}
	p.broadcast(s)
	p.stageNext()
	return nil
}

func (p *Player) MoveInQueue(from, to int) error {
	p.mu.Lock()
	if from >= 0 && from < len(p.queue) && to >= 0 && to < len(p.queue) {
		t := p.queue[from]
		p.queue = append(p.queue[:from], p.queue[from+1:]...)
		if from < to {
			to--
		}
		p.queue = append(p.queue[:to], append([]provider.Track{t}, p.queue[to:]...)...)

		switch {
		case from == p.idx:
			p.idx = to
		case from < p.idx && to >= p.idx:
			p.idx--
		case from > p.idx && to <= p.idx:
			p.idx++
		}
	}
	p.mu.Unlock()
	p.stageNext()
	return nil
}

func (p *Player) ClearQueue() error {
	p.gst.Stop()
	p.mu.Lock()
	p.queue = nil
	p.idx = 0
	p.state.Track = nil
	p.state.Playing = false
	s := p.state
	p.mu.Unlock()
	p.broadcast(s)
	return nil
}

func (p *Player) GetState() (*player.State, error) {
	s := p.currentState()
	return &s, nil
}

// Queue returns a snapshot copy of the current local playback queue.
func (p *Player) Queue() []provider.Track {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]provider.Track, len(p.queue))
	copy(out, p.queue)
	return out
}

// QueueIndex returns the index of the currently active track in Queue(), or -1 when empty.
func (p *Player) QueueIndex() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.queue) == 0 {
		return -1
	}
	return p.idx
}

func (p *Player) Subscribe() <-chan player.State {
	return p.bcast.Subscribe()
}

func (p *Player) Close() error {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.done)
		p.bcast.Close()
		if p.leveler != nil {
			p.leveler.Close()
		}
		if p.gst != nil {
			p.gst.Destroy()
		}
		p.outMu.Lock()
		if p.releaseCard != nil {
			p.releaseCard()
			p.releaseCard = nil
		}
		p.outMu.Unlock()
	})
	return nil
}

// StagedIDs lists the tracks whose files the engine may have opened to continue
// with after the current one.
func (p *Player) StagedIDs() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	ids := make([]string, 0, len(p.staged))
	for _, id := range p.staged {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// UpdateLibrary replaces the tracks queued IDs are looked up in, after the music
// folder was read again. Queued files that moved, given by their old ID, get
// their new path. Playback goes on.
func (p *Player) UpdateLibrary(tracks []provider.Track, moved map[string]provider.Track) {
	p.mu.Lock()
	p.allTracks = append([]provider.Track{}, tracks...)
	queue := slices.Clone(p.queue) // others may still read the old one
	for i, t := range queue {
		if now, ok := moved[t.ID]; ok {
			now.Container = t.Container
			queue[i] = now
		}
	}
	p.queue = queue
	p.mu.Unlock()
	if len(moved) > 0 {
		p.stageNext()
	}
}

// This replaces the internal queue with the given tracks. Called after
// the provider scans the music directory
func (p *Player) LoadTracks(tracks []provider.Track) {
	p.mu.Lock()
	p.allTracks = append([]provider.Track{}, tracks...)
	p.queue = append([]provider.Track{}, tracks...)
	p.idx = 0
	p.mu.Unlock()
}

func (p *Player) tracksForIDsLocked(ids []string) []provider.Track {
	byID := make(map[string]provider.Track, len(p.allTracks))
	for _, t := range p.allTracks {
		byID[t.ID] = t
	}
	out := make([]provider.Track, 0, len(ids))
	for _, id := range ids {
		t, ok := byID[id]
		if !ok && p.lookup != nil {
			t, ok = p.lookup(id)
		}
		if ok {
			out = append(out, t)
		}
	}
	return out
}

func (p *Player) pollState() {
	var ticker *time.Ticker
	var tickC <-chan time.Time
	stopTicker := func() {
		if ticker != nil {
			ticker.Stop()
			ticker = nil
			tickC = nil
		}
	}
	defer stopTicker()

	syncTicker := func() {
		p.mu.RLock()
		playing := p.state.Playing
		p.mu.RUnlock()
		if playing {
			if ticker == nil {
				ticker = time.NewTicker(500 * time.Millisecond)
				tickC = ticker.C
			}
		} else {
			stopTicker()
		}
	}

	syncTicker()
	for {
		select {
		case <-p.done:
			return
		case <-p.pollWakeCh:
			syncTicker()
		case <-tickC:
			p.mu.RLock()
			playing := p.state.Playing
			p.mu.RUnlock()
			if !playing {
				stopTicker()
				continue
			}
			pos := p.gst.Position()
			p.mu.Lock()
			if p.exclusive.id != "" {
				p.state.Output = p.exclusive.running()
			}
			if p.state.Playing {
				p.state.Position = pos
				if pos > time.Second {
					p.skips = 0
				}
			}
			s := p.state
			p.mu.Unlock()
			p.broadcast(s)
		}
	}
}

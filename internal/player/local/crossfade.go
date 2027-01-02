//go:build linux || (windows && cgo)

package local

import (
	"errors"
	"sync"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	fadeTick = 50 * time.Millisecond
	// The fade-out is set this long before it starts, ahead of the audio already
	// waiting in the output buffer.
	fadeLead = time.Second
)

// fadeEngine is a gstEngine that can take part in a crossfade.
type fadeEngine interface {
	gstEngine
	Duration() time.Duration
	FadeIn(uri string, d time.Duration)
	FadeOut(from, to time.Duration)
	SetFloat(on bool)
}

// engineHooks are the callbacks of one engine.
type engineHooks struct {
	eos         func()
	streamStart func(uri string)
	err         func(error)
}

// crossfader is a gstEngine that overlaps tracks by running two engines. The
// second one exists only once a crossfade has been staged; until then every call
// goes straight to the first.
type crossfader struct {
	newEngine func(engineHooks) (fadeEngine, error)
	hooks     engineHooks

	mu      sync.Mutex
	cur     fadeEngine // the track the listener is on
	other   fadeEngine // nil until needed
	tail    bool       // other is still fading out
	playing bool
	closed  bool
	next    string // staged for a crossfade
	fade    time.Duration
	armed   bool // the fade-out is set on cur

	float    bool
	spectrum bool
	volume   *float64
	eq       []float64
	rg       int
	loud     map[string][2]float64

	wake chan struct{}
	done chan struct{}
	wg   sync.WaitGroup
}

func newCrossfader(newEngine func(engineHooks) (fadeEngine, error), hooks engineHooks) (*crossfader, error) {
	c := &crossfader{
		newEngine: newEngine, hooks: hooks, loud: make(map[string][2]float64),
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	e, err := c.build()
	if err != nil {
		return nil, err
	}
	c.cur = e
	c.wg.Add(1)
	go c.run()
	return c, nil
}

// build makes an engine whose callbacks only count while it is the current one.
func (c *crossfader) build() (fadeEngine, error) {
	var self fadeEngine
	ready := make(chan struct{})
	current := func() bool {
		<-ready
		c.mu.Lock()
		defer c.mu.Unlock()
		if self == c.cur {
			return true
		}
		if c.tail { // the old track has ended or failed; release its output
			c.tail = false
			self.Stop()
		}
		return false
	}
	e, err := c.newEngine(engineHooks{
		eos: func() {
			if current() {
				c.hooks.eos()
			}
		},
		streamStart: func(uri string) {
			if current() {
				c.hooks.streamStart(uri)
			}
		},
		err: func(err error) {
			if current() {
				c.hooks.err(err)
			}
		},
	})
	self = e
	close(ready)
	return e, err
}

func (c *crossfader) run() {
	defer c.wg.Done()
	ticker := time.NewTicker(fadeTick)
	defer ticker.Stop()
	for {
		if !c.waiting() {
			select {
			case <-c.done:
				return
			case <-c.wake:
				continue
			}
		}
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if uri := c.step(); uri != "" {
				c.hooks.streamStart(uri)
			}
		}
	}
}

func (c *crossfader) waiting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.next != "" && c.playing && !c.closed
}

func (c *crossfader) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// step starts the staged crossfade when its time has come, and returns the URI
// it moved to.
func (c *crossfader) step() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.next == "" || !c.playing || c.closed {
		return ""
	}
	dur, pos := c.cur.Duration(), c.cur.Position()
	if dur <= c.fade || pos <= 0 {
		return "" // length unknown or too short: the end of the track moves on
	}
	left := dur - pos
	if !c.armed && left <= c.fade+fadeLead {
		c.cur.FadeOut(dur-c.fade, dur)
		c.armed = true
	}
	if left > c.fade {
		return ""
	}
	if c.other == nil {
		e, err := c.build()
		if err != nil {
			c.cur.FadeOut(0, 0)
			c.next, c.armed = "", false
			return ""
		}
		c.other = e
		c.configure(e)
	}
	uri := c.next
	c.cur, c.other = c.other, c.cur
	c.tail = true
	c.next, c.armed = "", false
	c.other.SetSpectrum(false)
	c.cur.SetSpectrum(c.spectrum)
	c.cur.FadeIn(uri, c.fade)
	return uri
}

func (c *crossfader) configure(e fadeEngine) {
	e.SetFloat(c.float)
	e.SetReplayGain(c.rg)
	if c.volume != nil {
		e.SetVolume(*c.volume)
	}
	if c.eq != nil {
		e.SetEqualizer(c.eq)
	}
	for uri, v := range c.loud {
		e.SetLoudness(uri, v[0], v[1])
	}
}

// each runs fn on every engine there is. The caller holds c.mu.
func (c *crossfader) each(fn func(fadeEngine)) {
	fn(c.cur)
	if c.other != nil {
		fn(c.other)
	}
}

// cutTail silences the track that is fading out. The caller holds c.mu.
func (c *crossfader) cutTail() {
	if c.tail {
		c.tail = false
		c.other.Stop()
	}
}

// StageFade sets the track to crossfade into over d. An empty URI cancels.
func (c *crossfader) StageFade(uri string, d time.Duration) {
	c.mu.Lock()
	if c.armed && (uri == "" || d != c.fade) {
		c.cur.FadeOut(0, 0)
		c.armed = false
	}
	c.next, c.fade = uri, d
	c.mu.Unlock()
	c.signal()
}

// EnableFades switches both engines to the format fades need.
func (c *crossfader) EnableFades(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.float = on
	c.each(func(e fadeEngine) { e.SetFloat(on) })
}

func (c *crossfader) PlayURI(uri string) {
	c.mu.Lock()
	c.cutTail()
	c.next, c.armed, c.playing = "", false, true
	c.cur.PlayURI(uri)
	c.mu.Unlock()
}

func (c *crossfader) Play() {
	c.mu.Lock()
	c.playing = true
	c.cur.Play()
	if c.tail {
		c.other.Play()
	}
	c.mu.Unlock()
	c.signal()
}

func (c *crossfader) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.playing = false
	c.cur.Pause()
	if c.tail {
		c.other.Pause()
	}
}

func (c *crossfader) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cutTail()
	c.next, c.armed, c.playing = "", false, false
	c.cur.Stop()
}

func (c *crossfader) Seek(pos time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cutTail()
	c.cur.Seek(pos)
}

func (c *crossfader) SetVolume(v float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.volume = &v
	c.each(func(e fadeEngine) { e.SetVolume(v) })
}

func (c *crossfader) SetEqualizer(gains []float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.eq = append([]float64{}, gains...)
	c.each(func(e fadeEngine) { e.SetEqualizer(gains) })
}

func (c *crossfader) SetReplayGain(mode int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rg = mode
	c.each(func(e fadeEngine) { e.SetReplayGain(mode) })
}

func (c *crossfader) SetLoudness(uri string, gain, peak float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.loud[uri] = [2]float64{gain, peak}
	c.each(func(e fadeEngine) { e.SetLoudness(uri, gain, peak) })
}

func (c *crossfader) SetSpectrum(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.spectrum = on
	c.cur.SetSpectrum(on)
}

func (c *crossfader) current() fadeEngine {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur
}

func (c *crossfader) Spectrum(n int) []float64 { return c.current().Spectrum(n) }

func (c *crossfader) Position() time.Duration { return c.current().Position() }

// SetOutput stops playback and changes the output of the current engine. The
// caller stages no crossfades while a device is set, so no other engine needs it.
func (c *crossfader) SetOutput(device string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cutTail()
	c.next, c.armed, c.playing = "", false, false
	o, ok := c.cur.(outputEngine)
	if !ok {
		return errors.New("not supported")
	}
	return o.SetOutput(device)
}

func (c *crossfader) SetNextURI(uri string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cur.SetNextURI(uri)
}

// Destroy must not hold c.mu while an engine shuts down: that waits for callbacks,
// which take it.
func (c *crossfader) Destroy() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	close(c.done)
	c.wg.Wait()
	c.cur.Destroy()
	if c.other != nil {
		c.other.Destroy()
	}
}

// fadeFor returns how long to crossfade between two tracks. Neighbours on an
// album stay gapless, and a fade never takes more than a third of a short track.
func fadeFor(d time.Duration, from, to provider.Track) time.Duration {
	if from.Album != "" && from.Album == to.Album && from.DiscNumber == to.DiscNumber &&
		from.TrackNumber > 0 && to.TrackNumber == from.TrackNumber+1 {
		return 0
	}
	for _, t := range []provider.Track{from, to} {
		if t.Duration > 0 {
			d = min(d, t.Duration/3)
		}
	}
	return max(0, d)
}

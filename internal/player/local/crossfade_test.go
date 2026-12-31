//go:build linux

package local

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/player/gst"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// fadeFake is an engine whose clock the test sets.
type fadeFake struct {
	fakeGST
	hooks   engineHooks
	dur     time.Duration
	out     [2]time.Duration
	in      time.Duration
	paused  bool
	vol     float64
	flt     bool
	destroy bool
}

func (f *fadeFake) do(fn func())                { f.mu.Lock(); defer f.mu.Unlock(); fn() }
func (f *fadeFake) Duration() (d time.Duration) { f.do(func() { d = f.dur }); return }
func (f *fadeFake) FadeOut(a, b time.Duration)  { f.do(func() { f.out = [2]time.Duration{a, b} }) }
func (f *fadeFake) SetFloat(on bool)            { f.do(func() { f.flt = on }) }
func (f *fadeFake) SetVolume(v float64)         { f.do(func() { f.vol = v }) }
func (f *fadeFake) Pause()                      { f.do(func() { f.paused = true }) }
func (f *fadeFake) Play()                       { f.do(func() { f.paused = false }) }
func (f *fadeFake) Destroy()                    { f.do(func() { f.destroy = true }) }
func (f *fadeFake) at(pos, dur time.Duration)   { f.do(func() { f.pos, f.dur = pos, dur }) }
func (f *fadeFake) FadeIn(u string, d time.Duration) {
	f.do(func() { f.uris = append(f.uris, u); f.in = d })
}

type fadeRig struct {
	*crossfader
	engines []*fadeFake
	starts  []string
	ends    int
}

// newFadeRig returns a crossfader playing "a". Tests call step themselves; the
// background loop is stopped so that it cannot interfere.
func newFadeRig(t *testing.T) *fadeRig {
	t.Helper()
	r := &fadeRig{}
	c, err := newCrossfader(func(h engineHooks) (fadeEngine, error) {
		e := &fadeFake{hooks: h}
		r.engines = append(r.engines, e)
		return e, nil
	}, engineHooks{
		eos:         func() { r.ends++ },
		streamStart: func(u string) { r.starts = append(r.starts, u) },
		err:         func(error) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	close(c.done)
	c.wg.Wait()
	c.done = make(chan struct{})
	r.crossfader = c
	c.PlayURI("a")
	return r
}

func TestCrossfadeSwitchesEngines(t *testing.T) {
	r := newFadeRig(t)
	r.EnableFades(true)
	r.SetVolume(0.4)
	r.StageFade("b", 5*time.Second)
	a := r.engines[0]
	a.at(10*time.Second, 60*time.Second)
	if r.step() != "" || a.out != ([2]time.Duration{}) {
		t.Fatal("too early")
	}
	a.at(54500*time.Millisecond, 60*time.Second)
	if r.step() != "" || a.out != [2]time.Duration{55 * time.Second, 60 * time.Second} {
		t.Fatalf("fade-out = %v", a.out)
	}
	if len(r.engines) != 1 {
		t.Fatal("second engine started too early")
	}
	a.at(55*time.Second, 60*time.Second)
	if got := r.step(); got != "b" || len(r.engines) != 2 {
		t.Fatalf("step = %q with %d engines", got, len(r.engines))
	}
	b := r.engines[1]
	if b.in != 5*time.Second || !slices.Equal(b.uris, []string{"b"}) || b.vol != 0.4 || !b.flt {
		t.Fatalf("second engine: %+v", b)
	}
	b.at(time.Second, 60*time.Second)
	if r.Position() != time.Second {
		t.Error("position must follow the new track")
	}
	r.Pause()
	if !a.paused || !b.paused {
		t.Error("pause must stop both tracks")
	}
	r.Play()
	if a.paused || b.paused {
		t.Error("play must resume both tracks")
	}
	a.hooks.eos()
	if r.ends != 0 || a.stopped != 1 {
		t.Errorf("end of the old track: ends=%d stopped=%d", r.ends, a.stopped)
	}
	b.hooks.eos()
	if r.ends != 1 {
		t.Error("end of the current track must be reported")
	}
}

func TestCrossfadeCanBeInterrupted(t *testing.T) {
	r := newFadeRig(t)
	r.StageFade("b", 5*time.Second)
	a := r.engines[0]
	a.at(54500*time.Millisecond, 60*time.Second)
	r.step()
	r.StageFade("", 0)
	if a.out != ([2]time.Duration{}) {
		t.Error("cancelling must undo the fade-out")
	}
	a.at(56*time.Second, 60*time.Second)
	if r.step() != "" {
		t.Error("cancelled, but still changed track")
	}
	for name, act := range map[string]func(){
		"skip": func() { r.PlayURI("c") }, "seek": func() { r.Seek(time.Second) }, "stop": func() { r.Stop() },
	} {
		r = newFadeRig(t)
		r.StageFade("b", 5*time.Second)
		r.engines[0].at(56*time.Second, 60*time.Second)
		if r.step() != "b" {
			t.Fatal("no crossfade")
		}
		act()
		if r.engines[0].stopped != 1 {
			t.Errorf("%s left the old track sounding", name)
		}
	}
}

func TestSecondEngineFailureFallsBack(t *testing.T) {
	r := newFadeRig(t)
	r.newEngine = func(engineHooks) (fadeEngine, error) { return nil, errors.New("no") }
	r.StageFade("b", 5*time.Second)
	a := r.engines[0]
	a.at(56*time.Second, 60*time.Second)
	if r.step() != "" || a.out != ([2]time.Duration{}) {
		t.Fatal("must keep playing the first track at full level")
	}
	a.hooks.eos()
	if r.ends != 1 {
		t.Error("the end of the track must still move on")
	}
}

func TestFadeFor(t *testing.T) {
	tr := func(album string, n int, d time.Duration) provider.Track {
		return provider.Track{Album: album, TrackNumber: n, Duration: d}
	}
	const m, s = time.Minute, time.Second
	for _, tc := range []struct {
		from, to provider.Track
		want     time.Duration
	}{
		{tr("A", 1, m), tr("B", 1, m), 6 * s},
		{tr("A", 1, m), tr("A", 2, m), 0},
		{tr("A", 1, m), tr("A", 5, m), 6 * s},
		{tr("", 1, m), tr("", 2, m), 6 * s},
		{tr("A", 1, m), tr("B", 1, 9*s), 3 * s},
	} {
		if got := fadeFor(6*s, tc.from, tc.to); got != tc.want {
			t.Errorf("%v → %v: %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
	if fadeFor(0, tr("A", 1, m), tr("B", 1, m)) != 0 {
		t.Error("off must stay off")
	}
}

// TestCrossfadeWithRealEngines plays three short files and checks that they
// overlap: the queue must finish earlier than the files take end to end.
func TestCrossfadeWithRealEngines(t *testing.T) {
	t.Setenv("MULTISTREAMER_NULL_AUDIO", "1")
	dir := t.TempDir()
	const rate, seconds = 8000, 4
	var tracks []provider.Track
	var ids []string
	for i := range 3 {
		n := uint32(rate * seconds * 2)
		b := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, 36+n)...)
		b = append(b, "WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00"...)
		b = binary.LittleEndian.AppendUint32(b, rate)
		b = binary.LittleEndian.AppendUint32(b, rate*2)
		b = append(b, "\x02\x00\x10\x00data"...)
		b = binary.LittleEndian.AppendUint32(b, n)
		b = append(b, make([]byte, n)...)
		f := filepath.Join(dir, fmt.Sprintf("%d.wav", i))
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
		tr := provider.Track{ID: "local:" + f, Title: f, Duration: seconds * time.Second}
		tracks, ids = append(tracks, tr), append(ids, tr.ID)
	}
	p, err := New(nil)
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = p.Close() }()
	if err := p.SetCrossfade(time.Second); err != nil {
		t.Fatal(err)
	}
	p.LoadTracks(tracks)
	if err := p.SetQueue(ids); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := p.SetPlaylist("", 0); err != nil {
		t.Fatal(err)
	}
	var order []string
	for time.Since(start) < 20*time.Second {
		st, _ := p.GetState()
		if st.Error != "" {
			t.Fatal(st.Error)
		}
		if st.Track != nil && (len(order) == 0 || order[len(order)-1] != st.Track.ID) {
			order = append(order, st.Track.ID)
		}
		if len(order) == 3 && !st.Playing {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !slices.Equal(order, ids) {
		t.Fatalf("played %v", order)
	}
	// 12 s end to end, less two overlaps of 1 s.
	if took := time.Since(start); took < 9500*time.Millisecond || took > 11500*time.Millisecond {
		t.Errorf("took %v, want about 10 s", took)
	}
}

func TestLevelerCachesResults(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a b.flac")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: f}).String()
	run := func() (measured int, applied float64) {
		got := make(chan float64, 1)
		l := newLeveler(filepath.Join(dir, "cache", "loudness.json"),
			func(context.Context, string) (float64, float64, bool, error) { measured++; return -4.5, 0.9, true, nil },
			func(_ string, gain, _ float64) { got <- gain })
		l.Want([]string{uri, uri})
		select {
		case applied = <-got:
		case <-time.After(5 * time.Second):
			t.Fatal("nothing applied")
		}
		l.Close()
		return measured, applied
	}
	if n, g := run(); n != 1 || g != -4.5 {
		t.Fatalf("first run: measured %d, gain %v", n, g)
	}
	if n, g := run(); n != 0 || g != -4.5 {
		t.Fatalf("second run must use the cache: measured %d, gain %v", n, g)
	}
	if err := os.WriteFile(f, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, _ := run(); n != 1 {
		t.Fatal("a changed file must be measured again")
	}
}

func TestReplayGainMeasuresUpcomingTracksFirst(t *testing.T) {
	p, _, ids := gaplessPlayer(t)
	seen := make(chan string, 8)
	p.leveler = newLeveler("", func(_ context.Context, uri string) (float64, float64, bool, error) {
		seen <- uri
		return 0, 0, false, nil
	}, func(string, float64, float64) {})
	if err := p.SetReplayGain(player.ReplayGainTrack); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{ids[1], ids[2], ids[0]} {
		want, _ := trackURI(provider.Track{ID: id})
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("measured %s, want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s was not measured", want)
		}
	}
}

var _ fadeEngine = (*gst.Player)(nil)

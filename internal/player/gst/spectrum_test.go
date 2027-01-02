//go:build linux || (windows && cgo)

package gst

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestSpectrumMatchesWhatIsHeard plays a second of silence and then a tone. The
// file is decoded far ahead of playback, so bars that follow decoding instead of
// the clock would show up early.
func TestSpectrumMatchesWhatIsHeard(t *testing.T) {
	const rate, silence = 48000, time.Second
	wav := pcmWAV(16, rate, 2*rate)
	data := wav[len(wav)-4*2*rate:]
	for i := rate; i < 2*rate; i++ {
		v := uint16(int16(16000 * math.Sin(2*math.Pi*1000*float64(i)/rate))) //nolint:gosec // PCM bits
		binary.LittleEndian.PutUint16(data[4*i:], v)
		binary.LittleEndian.PutUint16(data[4*i+2:], v)
	}
	f := filepath.Join(t.TempDir(), "tone.wav")
	if err := os.WriteFile(f, wav, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MULTISTREAMER_NULL_AUDIO", "1")
	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Destroy()
	if p.Spectrum(16) != nil {
		t.Fatal("levels before playback")
	}
	p.SetSpectrum(true)
	p.PlayURI(fileURI(t, f))
	var first time.Duration
	quiet := 0
	for end := time.Now().Add(10 * time.Second); first == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the tone never showed")
		}
		levels := p.Spectrum(16)
		switch pos := p.Position(); {
		case levels == nil:
		case slices.Max(levels) > 0.5:
			first = pos
		default:
			quiet++
		}
	}
	if quiet < 10 {
		t.Errorf("only %d frames during the silence", quiet)
	}
	if first < silence-150*time.Millisecond || first > silence+250*time.Millisecond {
		t.Errorf("tone showed at %v, want about %v", first, silence)
	}
	p.SetSpectrum(false)
	if p.Spectrum(16) != nil {
		t.Error("levels while off")
	}
}

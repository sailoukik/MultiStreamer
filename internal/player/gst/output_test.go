//go:build linux

package gst

import (
	"encoding/binary"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// capture plays first, then next gaplessly unless it is empty, and returns the
// samples that would reach the audio device.
func capture(t *testing.T, format string, rgMode int, first, next string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out.raw")
	p, err := newWithSink("audioconvert dithering=none ! audio/x-raw,format=" + format + " ! filesink location=" + out)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Destroy()
	p.SetReplayGain(rgMode)
	p.SetSpectrum(true) // watching the audio must not change it
	eos, errs := make(chan struct{}, 1), make(chan error, 4)
	p.OnEOS(func() { eos <- struct{}{} })
	p.OnError(func(e error) { errs <- e })
	p.playURIs(fileURI(t, first), fileURI(t, next), 0)
	select {
	case <-eos:
	case err := <-errs:
		t.Fatal(err)
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for the end of playback")
	}
	b, err := os.ReadFile(out) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fileURI(t *testing.T, path string) string {
	t.Helper()
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return (&url.URL{Scheme: "file", Path: abs}).String()
}

func floats(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

func needFLAC(t *testing.T) {
	t.Helper()
	if !hasElement("flacdec") || !hasElement("volume") {
		t.Skip("needs the GStreamer base and good plugins")
	}
}

const testFrames = 11025 // length of each testdata file

func TestReplayGainFollowsGaplessTracks(t *testing.T) {
	needFLAC(t)
	db := func(v float64) float64 { return math.Pow(10, v/20) }
	for _, tc := range []struct {
		name  string
		mode  int
		next  string
		gains [2]float64
	}{
		{"off", ReplayGainOff, "rg-boost", [2]float64{1, 1}},
		{"untagged track does not inherit gain", ReplayGainTrack, "untagged", [2]float64{db(-6), 1}},
		{"boost stops at the tagged peak", ReplayGainTrack, "rg-boost", [2]float64{db(-6), 2}},
		{"album falls back to track gain", ReplayGainAlbum, "rg-boost", [2]float64{db(-12), 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := floats(capture(t, "F32LE", tc.mode, "testdata/rg-cut.flac", "testdata/"+tc.next+".flac"))
			if len(got) != 2*testFrames {
				t.Fatalf("got %d samples, want %d with no gap or loss", len(got), 2*testFrames)
			}
			for i, v := range got {
				if want := 0.25 * tc.gains[i/testFrames]; math.Abs(float64(v)-want) > 1e-6 {
					t.Fatalf("sample %d (track %d) = %v, want %v", i, i/testFrames, v, want)
				}
			}
		})
	}
}

// TestNeutralPlaybackIsBitPerfect checks that 24-bit samples survive the whole
// filter chain when nothing is set to change them.
func TestNeutralPlaybackIsBitPerfect(t *testing.T) {
	const frames = 48000
	wav := pcmWAV(24, 96000, frames)
	data := wav[len(wav)-3*2*frames:] // stereo
	for i := range data {
		data[i] = byte((i*7919 ^ i>>5) & 0xff)
	}
	f := filepath.Join(t.TempDir(), "in.wav")
	if err := os.WriteFile(f, wav, 0o600); err != nil {
		t.Fatal(err)
	}
	got := capture(t, "S24LE", ReplayGainOff, f, "")
	if string(got) != string(data) {
		t.Fatalf("output differs from the source file (%d bytes, want %d)", len(got), len(data))
	}
}

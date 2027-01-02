//go:build linux || (windows && cgo)

package gst

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// toneWAV writes a 16-bit stereo 1 kHz sine and returns its path.
func toneWAV(t *testing.T, amp float64, rate, frames int) string {
	t.Helper()
	wav := pcmWAV(16, uint32(rate), uint32(frames)) //nolint:gosec // small test values
	data := wav[len(wav)-4*frames:]
	for i := range frames {
		v := uint16(int16(amp * 32767 * math.Sin(2*math.Pi*1000*float64(i)/float64(rate)))) //nolint:gosec // PCM bits
		binary.LittleEndian.PutUint16(data[4*i:], v)
		binary.LittleEndian.PutUint16(data[4*i+2:], v)
	}
	f := filepath.Join(t.TempDir(), "tone.wav")
	if err := os.WriteFile(f, wav, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// render plays files gaplessly through prepare's settings and returns the output.
func render(t *testing.T, prepare func(*Player), play func(*Player)) []float32 {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out.raw")
	p, err := newWithSink("audioconvert dithering=none ! audio/x-raw,format=F32LE ! filesink location=" + filepath.ToSlash(out))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Destroy()
	eos, errs := make(chan struct{}, 1), make(chan error, 4)
	p.OnEOS(func() { eos <- struct{}{} })
	p.OnError(func(e error) { errs <- e })
	prepare(p)
	play(p)
	select {
	case <-eos:
	case err := <-errs:
		t.Fatal(err)
	case <-time.After(20 * time.Second):
		t.Fatal("timed out")
	}
	b, err := os.ReadFile(out) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	return floats(b)
}

func TestFadeInOnlyTouchesItsOwnTrack(t *testing.T) {
	needFLAC(t)
	uri := fileURI(t, "testdata/untagged.flac")
	const rate, fade = 44100, 100 * time.Millisecond
	got := render(t, func(p *Player) { p.SetFloat(true) }, func(p *Player) { p.playURIs(uri, uri, fade) })
	if len(got) != 2*testFrames {
		t.Fatalf("%d samples, want %d", len(got), 2*testFrames)
	}
	for i, v := range got {
		want := 0.25
		if i < testFrames {
			want *= math.Min(1, float64(i)/(rate*fade.Seconds()))
		}
		if math.Abs(float64(v)-want) > 1e-5 {
			t.Fatalf("sample %d = %v, want %v", i, v, want)
		}
	}
}

func TestMeasuredGainAppliesToUntaggedFilesOnly(t *testing.T) {
	needFLAC(t)
	tagged, plain := fileURI(t, "testdata/rg-cut.flac"), fileURI(t, "testdata/untagged.flac")
	got := render(t, func(p *Player) {
		p.SetReplayGain(ReplayGainTrack)
		p.SetLoudness(tagged, 3, 0.25)
		p.SetLoudness(plain, 20, 0.5) // the peak allows only a doubling
	}, func(p *Player) { p.playURIs(plain, tagged, 0) })
	if len(got) != 2*testFrames {
		t.Fatalf("%d samples, want %d", len(got), 2*testFrames)
	}
	for i, v := range got {
		want := 0.5
		if i >= testFrames {
			want = 0.25 * math.Pow(10, -6.0/20)
		}
		if math.Abs(float64(v)-want) > 1e-6 {
			t.Fatalf("sample %d = %v, want %v", i, v, want)
		}
	}
}

func TestMeasureLoudness(t *testing.T) {
	needFLAC(t)
	// A stereo 1 kHz sine at -23 dBFS is -23 LUFS, so it needs +5 dB.
	amp := math.Pow(10, -23.0/20)
	gain, peak, ok, err := MeasureLoudness(context.Background(), fileURI(t, toneWAV(t, amp, 48000, 96000)))
	if err != nil || !ok || math.Abs(gain-5) > 0.1 || math.Abs(peak-amp) > 0.001 {
		t.Errorf("gain %.2f peak %.4f ok=%v err=%v", gain, peak, ok, err)
	}
	if _, _, ok, err := MeasureLoudness(context.Background(), fileURI(t, "testdata/rg-cut.flac")); ok || err != nil {
		t.Errorf("tagged file: ok=%v err=%v, want it left alone", ok, err)
	}
	bad := filepath.Join(t.TempDir(), "bad.flac")
	if err := os.WriteFile(bad, []byte("not audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := MeasureLoudness(context.Background(), fileURI(t, bad)); err == nil {
		t.Error("no error for a broken file")
	}
	if _, _, _, err := MeasureLoudness(context.Background(), "http://127.0.0.1:1/range/x"); err == nil {
		t.Error("no error for a stream")
	}
}

func TestFadeOut(t *testing.T) {
	needFLAC(t)
	uri := fileURI(t, toneWAV(t, 0.5, 48000, 2*48000))
	t.Setenv("MULTISTREAMER_NULL_AUDIO", "1")
	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Destroy()
	p.SetFloat(true)
	p.SetSpectrum(true)
	p.PlayURI(uri)
	for end := time.Now().Add(5 * time.Second); p.Position() < 200*time.Millisecond; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not playing")
		}
	}
	p.FadeOut(1200*time.Millisecond, 2*time.Second)
	rms := func() float64 {
		s, _ := p.heard()
		sum := 0.0
		for _, v := range s {
			sum += float64(v) * float64(v)
		}
		return math.Sqrt(sum / math.Max(1, float64(len(s))))
	}
	var before, late float64
	for end := time.Now().Add(5 * time.Second); late == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		switch pos := p.Position(); {
		case pos > 700*time.Millisecond && pos < 1100*time.Millisecond:
			before = rms()
		case pos > 1650*time.Millisecond && pos < 1850*time.Millisecond:
			late = rms()
		}
	}
	if math.Abs(before-0.5/math.Sqrt2) > 0.01 || late <= 0.02 || late > 0.6*before {
		t.Errorf("level %.3f before the fade, %.3f late in it", before, late)
	}
}

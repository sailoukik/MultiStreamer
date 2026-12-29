package loudness

import (
	"math"
	"testing"
)

type part struct{ db, seconds float64 }

func measure(rate, channels int, parts ...part) (float64, float64, bool) {
	m := New(rate, channels)
	n := 0
	for _, p := range parts {
		amp := math.Pow(10, p.db/20)
		buf := make([]float32, int(p.seconds*float64(rate))*channels)
		for i := range buf {
			buf[i] = float32(amp * math.Sin(2*math.Pi*1000*float64(n+i/channels)/float64(rate)))
		}
		n += len(buf) / channels
		m.Write(buf)
	}
	return m.Result()
}

// The levels are test cases from EBU Tech 3341, which allows 0.1 LU of error.
func TestReferenceSignals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		want  float64
		parts []part
	}{
		{"steady", -23, []part{{-23, 20}}},
		{"quiet", -33, []part{{-33, 20}}},
		{"relative gate", -23, []part{{-36, 10}, {-23, 60}, {-36, 10}}},
		{"absolute gate", -23, []part{{-72, 10}, {-36, 10}, {-23, 60}, {-36, 10}, {-72, 10}}},
	} {
		for _, rate := range []int{44100, 48000, 96000} {
			got, peak, ok := measure(rate, 2, tc.parts...)
			if !ok || math.Abs(got-tc.want) > 0.1 {
				t.Errorf("%s at %d: %.2f LUFS (ok=%v), want %.1f", tc.name, rate, got, ok, tc.want)
			}
			if want := math.Pow(10, tc.want/20); math.Abs(peak-want) > 0.001 {
				t.Errorf("%s at %d: peak %.4f, want %.4f", tc.name, rate, peak, want)
			}
		}
	}
}

func TestUnmeasurable(t *testing.T) {
	if _, _, ok := measure(48000, 2, part{-20, 0.3}); ok {
		t.Error("too short, but measured")
	}
	m := New(48000, 1)
	m.Write(make([]float32, 48000))
	if _, _, ok := m.Result(); ok {
		t.Error("silence, but measured")
	}
	if New(0, 2) != nil || New(48000, 0) != nil {
		t.Error("want nil for unusable formats")
	}
}

func BenchmarkMeter(b *testing.B) {
	m, buf := New(44100, 2), make([]float32, 88200)
	for b.Loop() {
		m.Write(buf)
	}
}

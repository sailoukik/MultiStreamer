package spectrum

import (
	"math"
	"testing"
)

func sine(hz float64, rate int, amp float64) []float32 {
	out := make([]float32, WindowSize(rate))
	for i := range out {
		out[i] = float32(amp * math.Sin(2*math.Pi*hz*float64(i)/float64(rate)))
	}
	return out
}

func TestToneLightsItsOwnBar(t *testing.T) {
	const n = 32
	for _, rate := range []int{44100, 48000, 96000, 192000} {
		for _, hz := range []float64{100, 1000, 8000} {
			got := Levels(sine(hz, rate, 0.5), rate, n)
			best := 0
			for i, v := range got {
				if v < 0 || v > 1 || math.IsNaN(v) {
					t.Fatalf("level %v out of range", v)
				}
				if v > got[best] {
					best = i
				}
			}
			want := int(n * math.Log(hz/minHz) / math.Log(maxHz/minHz))
			if best < want-1 || best > want+1 {
				t.Errorf("%v Hz at %d: loudest bar %d, want about %d", hz, rate, best, want)
			}
		}
	}
}

func TestLevelFollowsLoudness(t *testing.T) {
	peak := func(amp float64) float64 {
		m := 0.0
		for _, v := range Levels(sine(1000, 48000, amp), 48000, 24) {
			m = math.Max(m, v)
		}
		return m
	}
	// 20 dB quieter is 20/66 of the scale lower.
	if d := peak(0.5) - peak(0.05); math.Abs(d-20/-floorDB) > 0.02 {
		t.Errorf("20 dB moved the bar by %.3f", d)
	}
	if v := peak(0); v != 0 {
		t.Errorf("silence shows %v", v)
	}
}

func TestBadInput(t *testing.T) {
	if Levels(make([]float32, 100), 44100, 8) != nil || Levels(nil, 44100, 8) != nil || Levels(make([]float32, 64), 0, 8) != nil {
		t.Error("want nil for unusable input")
	}
}

func BenchmarkLevels(b *testing.B) {
	in := sine(1000, 44100, 0.5)
	for b.Loop() {
		Levels(in, 44100, 64)
	}
}

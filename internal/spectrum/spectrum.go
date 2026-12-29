// Package spectrum turns audio samples into the bar levels of a visualizer.
package spectrum

import (
	"math"
	"math/bits"
)

const (
	minHz   = 40.0
	maxHz   = 16000.0
	floorDB = -66.0
	// Music carries less energy the higher it goes. Tilting the scale lets
	// treble show next to bass.
	tiltPerOctave = 3.0
	tiltRefHz     = 1000.0
)

// WindowSize returns how many samples Levels wants at a sample rate: about 90 ms,
// long enough to separate bass notes.
func WindowSize(rate int) int {
	n := 4096
	for r := rate; r > 50000 && n < 32768; r /= 2 {
		n *= 2
	}
	return n
}

// Levels returns n bars from low to high frequency, each 0 to 1. The number of
// samples must be a power of two. It overwrites samples.
func Levels(samples []float32, rate, n int) []float64 {
	size := len(samples)
	if n <= 0 || rate <= 0 || size < 2 || size&(size-1) != 0 {
		return nil
	}
	buf := make([]complex128, size)
	for i, s := range samples {
		hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size))
		buf[i] = complex(float64(s)*hann, 0)
	}
	fft(buf)
	// A full-scale sine peaks at size/4 after the Hann window.
	scale := 4 / float64(size)
	hzPerBin := float64(rate) / float64(size)
	top := math.Min(maxHz, float64(rate)/2)
	edge := func(i int) float64 { return minHz * math.Pow(top/minHz, float64(i)/float64(n)) }
	out := make([]float64, n)
	for i := range out {
		lo, hi := edge(i), edge(i+1)
		first := int(math.Round(lo / hzPerBin))
		last := max(first, int(math.Round(hi/hzPerBin))-1)
		peak := 0.0
		for b := max(first, 1); b <= min(last, size/2-1); b++ {
			peak = math.Max(peak, math.Hypot(real(buf[b]), imag(buf[b])))
		}
		if peak == 0 {
			continue
		}
		db := 20*math.Log10(peak*scale) + tiltPerOctave*math.Log2(math.Sqrt(lo*hi)/tiltRefHz)
		out[i] = math.Min(1, math.Max(0, 1-db/floorDB))
	}
	return out
}

// fft is an in-place radix-2 transform. len(a) is a power of two.
func fft(a []complex128) {
	n := len(a)
	shift := bits.LeadingZeros(uint(n)) + 1
	for i := range a {
		if j := int(bits.Reverse(uint(i)) >> shift); i < j { //nolint:gosec // both stay below n
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size *= 2 {
		half := size / 2
		sin, cos := math.Sincos(-2 * math.Pi / float64(size))
		step := complex(cos, sin)
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := start; k < start+half; k++ {
				t := w * a[k+half]
				a[k], a[k+half] = a[k]+t, a[k]-t
				w *= step
			}
		}
	}
}

// Package loudness measures integrated loudness (ITU-R BS.1770, EBU R128).
package loudness

import "math"

// TargetLUFS is the ReplayGain 2 reference level.
const TargetLUFS = -18.0

const (
	absoluteGate = -70.0
	relativeGate = -10.0
)

type biquad struct{ b0, b1, b2, a1, a2 float64 }

type channel struct {
	weight float64
	z      [2][2]float64
}

// Meter measures one track. Use New.
type Meter struct {
	filters  [2]biquad // K-weighting: a high shelf, then a high pass
	channels []channel
	hop      int // frames in 100 ms
	n        int // frames in the current hop
	sum      float64
	hops     []float64 // weighted mean square of each 100 ms
	peak     float64
}

// New returns a meter for interleaved samples, or nil for an unusable format.
func New(rate, channels int) *Meter {
	if rate < 8000 || channels < 1 || channels > 8 {
		return nil
	}
	m := &Meter{channels: make([]channel, channels), hop: rate / 10}
	for i := range m.channels {
		m.channels[i].weight = 1
		if channels >= 6 { // FL FR FC LFE, then surrounds
			switch {
			case i == 3:
				m.channels[i].weight = 0
			case i > 3:
				m.channels[i].weight = 1.41
			}
		}
	}
	// The standard gives coefficients for 48 kHz; these are the analogue
	// prototypes behind them, so that any rate works.
	k := math.Tan(math.Pi * 1681.974450955533 / float64(rate))
	const q = 0.7071752369554196
	vh := math.Pow(10, 3.999843853973347/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	m.filters[0] = biquad{
		(vh + vb*k/q + k*k) / a0, 2 * (k*k - vh) / a0, (vh - vb*k/q + k*k) / a0,
		2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0,
	}
	k = math.Tan(math.Pi * 38.13547087602444 / float64(rate))
	const q2 = 0.5003270373238773
	a0 = 1 + k/q2 + k*k
	m.filters[1] = biquad{1, -2, 1, 2 * (k*k - 1) / a0, (1 - k/q2 + k*k) / a0}
	return m
}

// Write adds interleaved samples. It must hold whole frames.
func (m *Meter) Write(samples []float32) {
	nch := len(m.channels)
	for ; len(samples) >= nch; samples = samples[nch:] {
		for c := range m.channels {
			ch := &m.channels[c]
			x := float64(samples[c])
			if math.IsNaN(x) || math.IsInf(x, 0) {
				x = 0
			}
			m.peak = math.Max(m.peak, math.Abs(x))
			for i := range m.filters {
				f, z := &m.filters[i], &ch.z[i]
				y := f.b0*x + z[0]
				z[0] = f.b1*x - f.a1*y + z[1]
				z[1] = f.b2*x - f.a2*y
				x = y
			}
			m.sum += ch.weight * x * x
		}
		if m.n++; m.n == m.hop {
			m.hops = append(m.hops, m.sum/float64(m.hop))
			m.n, m.sum = 0, 0
		}
	}
}

func lufs(power float64) float64 { return -0.691 + 10*math.Log10(power) }

// Result returns the integrated loudness and the sample peak. ok is false when
// the track is silent or shorter than 400 ms.
func (m *Meter) Result() (loudness, peak float64, ok bool) {
	var blocks []float64 // 400 ms, overlapping by 75 %
	for i := 3; i < len(m.hops); i++ {
		p := (m.hops[i-3] + m.hops[i-2] + m.hops[i-1] + m.hops[i]) / 4
		if p > 0 && lufs(p) > absoluteGate {
			blocks = append(blocks, p)
		}
	}
	mean := func(gate float64) (float64, bool) {
		sum, n := 0.0, 0
		for _, p := range blocks {
			if lufs(p) > gate {
				sum += p
				n++
			}
		}
		return sum / math.Max(1, float64(n)), n > 0
	}
	p, ok := mean(absoluteGate)
	if !ok {
		return 0, m.peak, false
	}
	p, ok = mean(lufs(p) + relativeGate)
	if !ok {
		return 0, m.peak, false
	}
	return lufs(p), m.peak, true
}

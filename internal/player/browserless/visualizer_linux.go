//go:build linux

package browserless

import "github.com/sailoukik/MultiStreamer/internal/player"

var _ player.Visualizer = (*Player)(nil)

// SetSpectrum implements player.Visualizer.
func (p *Player) SetSpectrum(on bool) {
	p.withSink(func(s audioSink) {
		if v, ok := s.(player.Visualizer); ok {
			v.SetSpectrum(on)
		}
	})
}

// Spectrum implements player.Visualizer.
func (p *Player) Spectrum(n int) (levels []float64) {
	p.withSink(func(s audioSink) {
		if v, ok := s.(player.Visualizer); ok {
			levels = v.Spectrum(n)
		}
	})
	return levels
}

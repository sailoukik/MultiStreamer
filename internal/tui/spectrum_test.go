package tui

import (
	"math"
	"strings"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

type spectrumPlayer struct {
	player.Player
	on bool
}

func (p *spectrumPlayer) SetSpectrum(on bool) { p.on = on }
func (p *spectrumPlayer) Spectrum(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = 1
	}
	return out
}

func TestSpectrumToggleAndLayout(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	m := newModel(newMockPlayer())
	m.width, m.height = 100, 40
	m.executeCommand("spectrum")
	if !strings.Contains(m.errMsg, "not available") || m.cfg.GetSpectrum() {
		t.Fatalf("unsupported player: errMsg = %q", m.errMsg)
	}
	p := &spectrumPlayer{Player: newMockPlayer()}
	m.player = p
	m.playerState.Playing = true
	m.playerState.Track = &provider.Track{ID: "1", Title: "Song"}
	before := m.nowPlayingHeight()
	if cmd := m.executeCommand("spectrum"); cmd == nil || !p.on || !m.spec.running {
		t.Fatalf("not started: on=%v running=%v", p.on, m.spec.running)
	}
	if got := m.nowPlayingHeight(); got != before+spectrumHeight {
		t.Fatalf("height = %d, want %d", got, before+spectrumHeight)
	}
	msg := m.spectrumFrame()().(spectrumMsg)
	m.onSpectrum(msg)
	lines, _ := m.buildHeroViewDataPadded(m.width)
	if len(lines) != m.nowPlayingHeight() || !strings.Contains(lines[len(lines)-1], "██") {
		t.Fatalf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
	m.height = 24
	if m.nowPlayingHeight() != before {
		t.Error("a small window must keep its space for the queue")
	}
	m.height = 40
	m.playerState.Playing = false
	for range 40 {
		m.onSpectrum(spectrumMsg{})
	}
	if m.spec.running {
		t.Error("animation still running after a pause")
	}
	m.executeCommand("spectrum")
	if p.on || m.cfg.GetSpectrum() || m.nowPlayingHeight() != before {
		t.Error("not switched off")
	}
}

func TestSpectrumBarsFallGradually(t *testing.T) {
	m := newModel(newMockPlayer())
	m.onSpectrum(spectrumMsg{levels: []float64{1, 0}})
	m.onSpectrum(spectrumMsg{levels: []float64{0, 1}})
	if l := m.spec.levels; math.Abs(l[0]-(1-spectrumFall)) > 1e-9 || l[1] != 1 {
		t.Fatalf("levels = %v", l)
	}
}

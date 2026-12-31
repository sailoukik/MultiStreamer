package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
)

const (
	spectrumInterval  = 50 * time.Millisecond
	spectrumHeight    = 5    // rows
	spectrumMinScreen = 30   // rows needed before the visualizer takes any
	spectrumFall      = 0.07 // most a bar drops per frame
	spectrumMaxBars   = 64
)

// spectrumMsg carries one frame. levels is nil when nothing is being heard.
type spectrumMsg struct{ levels []float64 }

type spectrumView struct {
	running bool
	levels  []float64
}

// visualizer returns the player's visualizer, or nil if it has none.
func (m *Model) visualizer() player.Visualizer {
	v, _ := m.player.(player.Visualizer)
	return v
}

func (m *Model) toggleSpectrum() tea.Cmd {
	v := m.visualizer()
	if v == nil {
		m.errMsg = "the visualizer is not available with this player"
		m.errExpiry = time.Now().Add(3 * time.Second)
		return nil
	}
	on := !m.cfg.GetSpectrum()
	m.cfg.SetSpectrum(on)
	v.SetSpectrum(on)
	m.spec.levels = nil
	if err := m.cfg.Save(""); err != nil {
		m.appendLog(fmt.Sprintf("[spectrum] config save error: %v", err))
	}
	if on && m.spectrumRows() == 0 {
		m.errMsg = fmt.Sprintf("visualizer on; it shows once the window is at least %d rows tall", spectrumMinScreen)
		m.errExpiry = time.Now().Add(4 * time.Second)
	}
	var cmds []tea.Cmd
	m.ensureSpectrum(&cmds)
	return tea.Batch(cmds...)
}

// spectrumRows is how many rows the visualizer takes in Now Playing.
func (m *Model) spectrumRows() int {
	if m.lyricsOpen() || m.height < spectrumMinScreen || !m.cfg.GetSpectrum() || m.visualizer() == nil {
		return 0
	}
	return spectrumHeight
}

func (m *Model) spectrumMoving() bool {
	if m.spectrumRows() == 0 {
		return false
	}
	if m.playerState.Playing {
		return true
	}
	for _, l := range m.spec.levels { // let the bars fall after a pause
		if l > 0 {
			return true
		}
	}
	return false
}

func (m *Model) ensureSpectrum(cmds *[]tea.Cmd) {
	if !m.spec.running && m.spectrumMoving() {
		m.spec.running = true
		*cmds = append(*cmds, m.spectrumFrame())
	}
}

// spectrumFrame reads the next frame off the UI loop.
func (m *Model) spectrumFrame() tea.Cmd {
	v, playing := m.visualizer(), m.playerState.Playing
	bars := min(spectrumMaxBars, max(0, m.width-4+1)/3)
	return tea.Tick(spectrumInterval, func(time.Time) tea.Msg {
		if v == nil || !playing {
			return spectrumMsg{}
		}
		return spectrumMsg{levels: v.Spectrum(bars)}
	})
}

// onSpectrum shows a frame: bars jump up at once and fall gradually.
func (m *Model) onSpectrum(msg spectrumMsg) tea.Cmd {
	old := m.spec.levels
	next := msg.levels
	if next == nil {
		next = make([]float64, len(old))
	}
	for i := range next {
		if len(old) == len(next) {
			next[i] = math.Max(next[i], old[i]-spectrumFall)
		}
	}
	m.spec.levels = next
	if !m.spectrumMoving() {
		m.spec.running = false
		return nil
	}
	return m.spectrumFrame()
}

// withSpectrum adds the visualizer below the track info. The input is cached by
// the caller, so it is copied rather than extended.
func (m *Model) withSpectrum(lines []string, width int) []string {
	rows := m.spectrumRows()
	if rows == 0 {
		return lines
	}
	out := make([]string, 0, len(lines)+rows)
	out = append(out, lines...)
	for _, l := range renderSpectrum(m.spec.levels, rows) {
		out = append(out, padRight(centerStr(l, width), width))
	}
	return out
}

// renderSpectrum draws two-column bars with one-column gaps, top row first.
func renderSpectrum(levels []float64, rows int) []string {
	eighths := []rune(" ▁▂▃▄▅▆▇█")
	out := make([]string, rows)
	for r := range rows {
		var sb strings.Builder
		below := float64(rows - 1 - r)
		for i, l := range levels {
			if i > 0 {
				sb.WriteByte(' ')
			}
			c := eighths[int(math.Round(8*min(1, max(0, l*float64(rows)-below))))]
			sb.WriteRune(c)
			sb.WriteRune(c)
		}
		if len(levels) > 0 {
			shade := styles.GlowPalette[len(styles.GlowPalette)-1-r*(len(styles.GlowPalette)-1)/max(1, rows)]
			out[r] = lipgloss.NewStyle().Foreground(shade).Render(sb.String())
		}
	}
	return out
}

package tui

import (
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/sailoukik/MultiStreamer/internal/tui/bigtext"
)

const (
	lyricsInterval = 33 * time.Millisecond
	// A player may still report the old position for a moment after a seek.
	lyricsSeekHold = 1500 * time.Millisecond
	lyricsJitter   = 80 * time.Millisecond
)

type lyricsFrameMsg struct{}

// songClock estimates the position between the player's updates, which come too
// seldom to follow single words.
type songClock struct {
	pos       time.Duration
	at        time.Time
	playing   bool
	seekUntil time.Time
}

func (c *songClock) now(t time.Time) time.Duration {
	if !c.playing {
		return c.pos
	}
	return c.pos + t.Sub(c.at)
}

// sync takes in what the player reports.
func (c *songClock) sync(pos time.Duration, playing bool, t time.Time) {
	off := (pos - c.now(t)).Abs()
	if t.Before(c.seekUntil) && off > time.Second {
		pos = c.now(t)
	} else if playing && c.playing && off < lyricsJitter {
		pos = c.now(t) // small corrections would make the words stutter
	}
	c.pos, c.at, c.playing = pos, t, playing
}

func (c *songClock) seek(pos time.Duration, t time.Time) {
	c.pos, c.at, c.seekUntil = pos, t, t.Add(lyricsSeekHold)
}

type lyricsAnim struct {
	clock   songClock
	running bool
	last    time.Time
}

// loadBigFont returns the font for large lyrics, or nil if the terminal cannot
// show them. It may read files, so call it off the UI loop.
func loadBigFont() *bigtext.Font {
	if !bigtext.Supported(os.Getenv, colorprofile.Detect(os.Stdout, os.Environ())) {
		return nil
	}
	font, err := bigtext.Load()
	if err != nil {
		return nil
	}
	return font
}

// lyricsOpen reports whether the lyrics panel is the active one.
func (m *Model) lyricsOpen() bool {
	return m.lyricsP != nil && m.activePanel >= 0 && m.activePanel < len(m.panels) &&
		m.panels[m.activePanel] == m.lyricsP
}

func (m *Model) lyricsVisible() bool {
	return m.lyricsOpen() && m.mode == modeNormal && !m.debugView && m.introStep == introDone
}

// ensureLyricsFrames starts the animation when there is something to move.
func (m *Model) ensureLyricsFrames(cmds *[]tea.Cmd) {
	if m.lyr.running || !m.lyricsNeedFrame() {
		return
	}
	m.lyr.running = true
	m.lyr.last = time.Now()
	*cmds = append(*cmds, func() tea.Msg { return lyricsFrameMsg{} })
}

func (m *Model) lyricsNeedFrame() bool {
	if !m.lyricsVisible() {
		return m.lyricsP.m.HoldsImages()
	}
	return m.lyricsP.m.Unsettled() || (m.lyr.clock.playing && m.lyricsP.m.Synced())
}

func (m *Model) onLyricsFrame(now time.Time) tea.Cmd {
	dt := min(now.Sub(m.lyr.last), 100*time.Millisecond)
	m.lyr.last = now
	var out string
	if m.lyricsVisible() {
		// The layout may have changed since the last view.
		m.lyricsP.SetSize(m.activePanelInnerWidth(), m.panelHeight())
		m.lyricsP.m.SetPosition(m.lyr.clock.now(now))
		out = m.lyricsP.m.Frame(dt, m.lyr.clock.playing)
	} else {
		out = m.lyricsP.m.FreeImages()
	}
	var cmds []tea.Cmd
	if out != "" {
		cmds = append(cmds, tea.Raw(out))
	}
	if m.lyr.running = m.lyricsNeedFrame(); m.lyr.running {
		cmds = append(cmds, tea.Tick(lyricsInterval, func(time.Time) tea.Msg { return lyricsFrameMsg{} }))
	}
	return tea.Batch(cmds...)
}

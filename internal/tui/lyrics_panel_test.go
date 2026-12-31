package tui

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/lyrics"
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/tui/views"
)

func TestSongClock(t *testing.T) {
	t0 := time.Now()
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	var c songClock
	c.sync(10*time.Second, true, t0)
	if got := c.now(at(300)); got != 10300*time.Millisecond {
		t.Errorf("between updates: %v", got)
	}
	c.sync(10450*time.Millisecond, true, at(500))
	if got := c.now(at(500)); got != 10500*time.Millisecond {
		t.Errorf("a small difference must not move the words back: %v", got)
	}
	c.sync(12*time.Second, true, at(1000))
	if got := c.now(at(1000)); got != 12*time.Second {
		t.Errorf("a large difference must be taken over: %v", got)
	}
	c.seek(60*time.Second, at(1000))
	c.sync(12100*time.Millisecond, true, at(1100))
	if got := c.now(at(1100)); got != 60100*time.Millisecond {
		t.Errorf("an old position right after a seek must be ignored: %v", got)
	}
	c.sync(13*time.Second, true, at(3000))
	if got := c.now(at(3000)); got != 13*time.Second {
		t.Errorf("a seek that failed must not be believed for long: %v", got)
	}
	c.sync(13*time.Second, false, at(3100))
	if got := c.now(at(9000)); got != 13*time.Second {
		t.Errorf("a paused song does not move: %v", got)
	}
}

func TestLyricsPanelClickSeeksAndAnimates(t *testing.T) {
	plyr := newMockPlayer()
	m := newModel(plyr)
	m.introStep = introDone
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	track := &provider.Track{ID: "t1", Title: "Song", Duration: time.Minute}
	_, _ = m.Update(playerStateMsg(player.State{Track: track, Playing: true}))
	m.activatePanel(slices.IndexFunc(m.panels, func(p ContentView) bool { return p == m.lyricsP }))
	_, cmd := m.Update(lyricsResultMsg{trackID: "t1", authGen: m.authGen, result: &lyrics.Result{Synced: true, Lines: []lyrics.Line{
		{Start: 0, Text: "first"},
		{Start: 9 * time.Second, Text: "second line", Words: []lyrics.Word{{Start: 9 * time.Second, Text: "second "}, {Start: 11 * time.Second, Text: "line"}}},
	}}})
	if cmd == nil || !m.lyr.running {
		t.Fatal("the words do not move while the song plays")
	}
	if m.trackInfoHeight() != 7 || m.spectrumRows() != 0 {
		t.Error("lyrics must get the room of the visualizer and the large cover")
	}

	y := 1 + 2 + m.nowPlayingHeight() + 1 + 1 // second row of the panel
	cmd = m.handleMouse(tea.MouseClickMsg{X: 2 + len("second "), Y: y, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("click ignored")
	}
	msg, ok := cmd().(views.LyricsSeekMsg)
	if !ok || msg.Position != 11*time.Second {
		t.Fatalf("click gave %+v, want a seek to 11s", msg)
	}
	_, _ = m.Update(msg)
	if m.lyr.clock.pos != 11*time.Second {
		t.Errorf("clock at %v after the seek", m.lyr.clock.pos)
	}

	// Closing the panel ends the animation.
	m.activePanel = -1
	_, _ = m.Update(lyricsFrameMsg{})
	if m.lyr.running {
		t.Error("frames go on while the lyrics are closed")
	}
}

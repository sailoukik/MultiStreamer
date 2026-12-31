package tui

import (
	"strings"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/player"
)

type replayGainPlayer struct {
	player.Player
	mode string
}

func (p *replayGainPlayer) SetReplayGain(mode string) error { p.mode = mode; return nil }

func TestReplayGainCommand(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	m := newModel(newMockPlayer())
	if m.executeCommand("replaygain track") != nil || !strings.Contains(m.errMsg, "not available") {
		t.Fatalf("unsupported player: errMsg = %q", m.errMsg)
	}
	p := &replayGainPlayer{Player: newMockPlayer()}
	m.player = p
	if m.executeCommand("replaygain loud") != nil || !strings.Contains(m.errMsg, "requires") {
		t.Fatalf("bad mode: errMsg = %q", m.errMsg)
	}
	cmd := m.executeCommand("replaygain album")
	if cmd == nil {
		t.Fatal("no command returned")
	}
	if msg := cmd(); msg != nil {
		t.Fatalf("command returned %v", msg)
	}
	if p.mode != "album" || m.cfg.GetReplayGain() != "album" {
		t.Fatalf("player mode %q, config %q, want album", p.mode, m.cfg.GetReplayGain())
	}
}

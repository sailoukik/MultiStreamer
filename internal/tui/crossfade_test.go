package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/player"
)

type crossfadePlayer struct {
	player.Player
	d time.Duration
}

func (p *crossfadePlayer) SetCrossfade(d time.Duration) error { p.d = d; return nil }

func TestCrossfadeCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	m := newModel(newMockPlayer())
	if m.executeCommand("crossfade 5") != nil || !strings.Contains(m.errMsg, "not available") || m.cfg.GetCrossfade() != 0 {
		t.Fatalf("unsupported player: %q", m.errMsg)
	}
	p := &crossfadePlayer{Player: newMockPlayer()}
	m.player = p
	for _, bad := range []string{"13", "-1", "x", "2.5"} {
		if m.executeCommand("crossfade "+bad) != nil || !strings.Contains(m.errMsg, "requires") {
			t.Errorf("%q accepted", bad)
		}
	}
	for arg, want := range map[string]int{"5": 5, "off": 0, "12": 12, "0": 0} {
		cmd := m.executeCommand("crossfade " + arg)
		if cmd == nil {
			t.Fatalf("%q refused: %s", arg, m.errMsg)
		}
		if msg := cmd(); msg != nil {
			t.Fatal(msg)
		}
		if p.d != time.Duration(want)*time.Second || m.cfg.GetCrossfade() != want {
			t.Errorf("%q: player %v, config %d", arg, p.d, m.cfg.GetCrossfade())
		}
	}
}

package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/player"
)

type exclusivePlayer struct {
	player.Player
	calls     []string
	ownVolume bool
	fail      error
}

func (p *exclusivePlayer) ExclusiveCard(name string) (string, bool, error) {
	if name == "" {
		name = "DAC"
	}
	return name, p.ownVolume, nil
}

func (p *exclusivePlayer) SetExclusive(card string) error {
	p.calls = append(p.calls, "card "+card)
	return p.fail
}

func (p *exclusivePlayer) SetVolume(v float64) error {
	if v == safeVolume {
		p.calls = append(p.calls, "lower")
	}
	return nil
}

func TestExclusiveCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	m := newModel(newMockPlayer())
	if m.executeCommand("exclusive on") != nil || !strings.Contains(m.errMsg, "not available") {
		t.Fatalf("unsupported player: %q", m.errMsg)
	}
	p := &exclusivePlayer{Player: newMockPlayer(), ownVolume: true}
	m.player = p
	run := func(cmd string) {
		t.Helper()
		m.Update(m.executeCommand(cmd)())
	}
	m.cfg.SetVolume(0.9)
	run("exclusive on")
	if m.cfg.GetExclusive() != "DAC" || !slices.Equal(p.calls, []string{"card DAC"}) {
		t.Fatalf("on: %q, %v", m.cfg.GetExclusive(), p.calls)
	}
	run("exclusive off")
	if m.cfg.GetExclusive() != "" {
		t.Fatal("still set after off")
	}
	// Without a volume control the level drops before the card opens.
	p.ownVolume, p.calls = false, nil
	run("exclusive JA11")
	if m.cfg.GetExclusive() != "JA11" || !slices.Equal(p.calls, []string{"lower", "card JA11"}) {
		t.Fatalf("named: %q, %v", m.cfg.GetExclusive(), p.calls)
	}
	p.fail = errors.New("busy")
	run("exclusive Other")
	if m.cfg.GetExclusive() != "JA11" || !strings.Contains(m.errMsg, "busy") {
		t.Fatalf("failure: %q, %q", m.cfg.GetExclusive(), m.errMsg)
	}
}

func TestOutputIsShownOnlyWhilePlaying(t *testing.T) {
	s := player.State{Output: "DAC 24/96", Playing: true}
	if got := withOutput("FLAC 24/96", s); got != "FLAC 24/96 → DAC 24/96" {
		t.Errorf("playing: %q", got)
	}
	s.Playing = false
	if got := withOutput("FLAC 24/96", s); got != "FLAC 24/96" {
		t.Errorf("paused: %q", got)
	}
}

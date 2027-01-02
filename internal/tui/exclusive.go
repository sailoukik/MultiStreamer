package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/player"
)

// safeVolume is the most MultiStreamer starts with on a card that has no volume control
// of its own, where the system volume no longer applies.
const safeVolume = 0.2

// exclusiveMsg reports that direct output to card started, or ended if card is "".
type exclusiveMsg struct {
	card    string
	lowered bool
}

func (m *Model) exclusiveCommand(arg string) tea.Cmd {
	m.errExpiry = time.Now().Add(4 * time.Second)
	ex, ok := m.player.(player.ExclusiveOutput)
	if !ok {
		m.errMsg = "exclusive output is not available with this player"
		return nil
	}
	if arg == "" {
		m.errMsg = "exclusive output is off; use :exclusive <on|off|card name>"
		if c := m.cfg.GetExclusive(); c != "" {
			m.errMsg = "exclusive output is set to " + c + "; use :exclusive off to share it again"
		}
		return nil
	}
	name := arg
	if strings.EqualFold(arg, "on") {
		name = ""
	}
	p, volume := m.player, m.cfg.VolumeOrDefault()
	return func() tea.Msg {
		if strings.EqualFold(arg, "off") {
			if err := ex.SetExclusive(""); err != nil {
				return errMsg{err}
			}
			return exclusiveMsg{}
		}
		card, ownVolume, err := ex.ExclusiveCard(name)
		if err != nil {
			return errMsg{err}
		}
		msg := exclusiveMsg{card: card, lowered: !ownVolume && volume > safeVolume}
		if msg.lowered { // before the card opens
			if err := p.SetVolume(safeVolume); err != nil {
				return errMsg{err}
			}
		}
		if err := ex.SetExclusive(card); err != nil {
			if msg.lowered {
				_ = p.SetVolume(volume)
			}
			return errMsg{err}
		}
		return msg
	}
}

func (m *Model) exclusiveChanged(msg exclusiveMsg) tea.Cmd {
	m.errExpiry = time.Now().Add(6 * time.Second)
	switch {
	case msg.card == "":
		m.errMsg = "exclusive output is off"
	case msg.lowered:
		m.errMsg = fmt.Sprintf("playing directly to %s; the system volume does not apply to it, so MultiStreamer is now at %.0f%%", msg.card, safeVolume*100)
	default:
		m.errMsg = "playing directly to " + msg.card
	}
	m.appendLog("[exclusive] " + m.errMsg)
	m.cfg.SetExclusive(msg.card)
	cfg := m.cfg
	return func() tea.Msg {
		if msg.lowered {
			return saveVolumeMsg{safeVolume} // saves the rest too
		}
		if err := cfg.Save(""); err != nil {
			return errMsg{fmt.Errorf("saving exclusive output: %w", err)}
		}
		return nil
	}
}

// withOutput adds what the sound card runs at to the quality of the track.
func withOutput(quality string, s player.State) string {
	if s.Output == "" || !s.Playing {
		return quality
	}
	return strings.TrimSpace(quality + " → " + s.Output)
}

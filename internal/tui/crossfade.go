package tui

import (
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/player"
)

func (m *Model) crossfadeCommand(arg string) tea.Cmd {
	m.errExpiry = time.Now().Add(4 * time.Second)
	cf, ok := m.player.(player.Crossfader)
	if !ok {
		m.errMsg = "crossfade is not available with this player"
		return nil
	}
	if arg == "" {
		m.errMsg = "crossfade is off; use :crossfade <off|1-12>"
		if s := m.cfg.GetCrossfade(); s > 0 {
			m.errMsg = fmt.Sprintf("crossfade is %d s; use :crossfade <off|1-12>", s)
		}
		return nil
	}
	seconds, err := strconv.Atoi(arg)
	if arg == "off" {
		seconds, err = 0, nil
	}
	if err != nil || !m.cfg.SetCrossfade(seconds) {
		m.errMsg = fmt.Sprintf(":crossfade requires off or 1 to %d seconds", config.MaxCrossfade)
		return nil
	}
	m.appendLog("[crossfade] → " + arg)
	cfg := m.cfg
	return func() tea.Msg {
		if err := cf.SetCrossfade(time.Duration(seconds) * time.Second); err != nil {
			return errMsg{err}
		}
		if err := cfg.Save(""); err != nil {
			return errMsg{fmt.Errorf("saving crossfade: %w", err)}
		}
		return nil
	}
}

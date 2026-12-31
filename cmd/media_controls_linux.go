//go:build linux

package cmd

import (
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/player/mpris"
)

// startMediaControls publishes p over MPRIS, for media keys and desktop widgets.
// Without a session bus the player simply runs without them.
func startMediaControls(p player.Player) {
	srv, err := mpris.NewServer(p)
	if err != nil {
		return
	}
	go func() {
		defer func() { _ = srv.Close() }()
		for st := range p.Subscribe() {
			srv.Update(st)
		}
	}()
}

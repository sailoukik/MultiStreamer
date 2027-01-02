//go:build windows

package cmd

import (
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/player/smtc"
)

// startMediaControls publishes p to the System Media Transport Controls, which
// the media keys, the volume flyout and widgets such as YASB use. Without them
// the player simply runs on.
func startMediaControls(p player.Player) {
	_ = serveSMTC(p, func(string) {})
}

func serveSMTC(p player.Player, log func(string)) error {
	srv, err := smtc.NewServer(p, log)
	if err != nil {
		return err
	}
	updates := p.Subscribe()
	go func() {
		defer func() { _ = srv.Close() }()
		for st := range updates {
			srv.Update(st)
		}
	}()
	return nil
}

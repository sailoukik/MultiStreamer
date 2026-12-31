package cmd

import (
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/playactivity"
	playerpkg "github.com/sailoukik/MultiStreamer/internal/player"
)

// startPlayActivity reports plays to Apple Music so they show up in Recently
// Played and in the recommendations (#298). The returned function reports the
// end of the song being played and must be called on exit.
func startPlayActivity(cfg *config.Config, player interface {
	Subscribe() <-chan playerpkg.State
}, log func(string)) func() {
	if !cfg.ListeningHistoryEnabled() {
		return func() {}
	}
	reporter := playactivity.New(func() (string, string, string) {
		dev, user := cfg.GetAppleTokens()
		return dev, user, cfg.Storefront()
	}, nil, log)
	go func() {
		for st := range player.Subscribe() {
			reporter.Update(st)
		}
	}()
	return reporter.Close
}

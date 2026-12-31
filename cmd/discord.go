package cmd

import (
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/discord"
	playerpkg "github.com/sailoukik/MultiStreamer/internal/player"
)

func startDiscordRPC(cfg *config.Config, player interface {
	Subscribe() <-chan playerpkg.State
}, log func(string)) func() {
	if noDiscord || !cfg.DiscordRPCEnabled() {
		return func() {}
	}
	clientID := cfg.DiscordClientID
	if clientID == "" {
		clientID = discord.DefaultClientID
	}
	svc := discord.Start(clientID, player, log)
	return func() {
		_ = svc.Close()
	}
}

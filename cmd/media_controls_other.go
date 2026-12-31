//go:build !linux

package cmd

import "github.com/simone-vibes/vibez/internal/player"

// startMediaControls does nothing here: MPRIS is a Linux D-Bus protocol.
func startMediaControls(player.Player) {}

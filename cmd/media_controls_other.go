//go:build !linux && !windows

package cmd

import "github.com/sailoukik/MultiStreamer/internal/player"

// startMediaControls does nothing here.
func startMediaControls(player.Player) {}

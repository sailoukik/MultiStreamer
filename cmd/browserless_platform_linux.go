//go:build linux

package cmd

import (
	"fmt"

	"github.com/sailoukik/MultiStreamer/internal/player/browserless"
)

func browserlessBackendLabel(audioBitrateKbps int) string {
	return fmt.Sprintf("Browserless (In-Process Widevine + GStreamer) · %d kbps AAC", audioBitrateKbps)
}

func setupBrowserlessPlatform(p *browserless.Player, _ func(string)) {
	startMediaControls(p)
}

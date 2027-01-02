//go:build windows

package cmd

import (
	"fmt"

	"github.com/sailoukik/MultiStreamer/internal/player/browserless"
)

func browserlessBackendLabel(audioBitrateKbps int) string {
	return fmt.Sprintf("Browserless (In-Process Widevine + Media Foundation) · %d kbps AAC", audioBitrateKbps)
}

// setupBrowserlessPlatform publishes playback to the media keys. When that
// cannot start, MultiStreamer logs why and plays on.
func setupBrowserlessPlatform(p *browserless.Player, log func(string)) {
	if err := serveSMTC(p, log); err != nil {
		log("[smtc] media keys and the now-playing widget are unavailable: " + err.Error())
	}
}

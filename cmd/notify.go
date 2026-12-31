package cmd

import (
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/notify"
	playerpkg "github.com/sailoukik/MultiStreamer/internal/player"
)

var desktopNotifications bool

// startDesktopNotifications starts standalone OS track-change toast
// notifications when opted in via --notifications or "desktop_notifications": true.
func startDesktopNotifications(cfg *config.Config, player interface {
	Subscribe() <-chan playerpkg.State
}, iconPath string, debugLog func(string)) func() {
	if !desktopNotifications && !cfg.DesktopNotificationsEnabled() {
		return func() {}
	}
	svc := notify.Start(player, notify.Options{
		IconPath: iconPath,
		Log:      debugLog,
	})
	return func() {
		_ = svc.Close()
	}
}

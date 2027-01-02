package views

import (
	"charm.land/lipgloss/v2"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
)

// HiResBadge marks a file that is better than CD quality.
func HiResBadge() string {
	return lipgloss.NewStyle().Background(styles.ColorPrimary).Foreground(styles.ColorBg).Bold(true).Render(" HI-RES ")
}

func titleWithBadge(t provider.Track) string {
	if t.HiRes() {
		return t.Title + " " + HiResBadge()
	}
	return t.Title
}

// describeTrack returns the line below a song's title. Local files show their
// quality, such as "FLAC 24/96 · 2903 kbps", before the album, which may be cut.
func describeTrack(t provider.Track) string {
	line := t.Artist + " — " + t.Album
	if t.LocalPath != "" && t.LocalFormat != "" {
		return t.LocalQuality() + " · " + line
	}
	return line
}

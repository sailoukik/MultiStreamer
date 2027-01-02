//go:build windows

package local

const platformName = "Windows"

// The GStreamer plugins that come with the Windows download play all of these.
var supportedExts = map[string]bool{
	".mp3":  true,
	".flac": true,
	".m4a":  true,
	".ogg":  true,
	".wav":  true,
	".aiff": true,
	".aif":  true,
}

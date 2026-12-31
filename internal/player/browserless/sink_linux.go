//go:build linux

package browserless

import "github.com/sailoukik/MultiStreamer/internal/player/gst"

func newAudioSink() (audioSink, error) {
	if err := gst.EnsureAACDecoder(); err != nil {
		return nil, err
	}
	return gst.New()
}

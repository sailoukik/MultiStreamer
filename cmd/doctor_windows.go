//go:build windows && cgo

package cmd

import (
	"slices"

	"github.com/sailoukik/MultiStreamer/internal/player/gst"
)

func soundDevices() (names []string, known bool) {
	for _, o := range gst.Outputs() {
		if !slices.Contains(names, o.Name) {
			names = append(names, o.Name)
		}
	}
	return names, true
}

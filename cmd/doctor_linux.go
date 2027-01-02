//go:build linux

package cmd

// soundDevices is unknown here: the sound server picks the device.
func soundDevices() (names []string, known bool) { return nil, false }

//go:build linux

package gst

// useBundledPlugins does nothing: Linux uses the system's GStreamer.
func useBundledPlugins() {}

// checkExclusive does nothing: ALSA reports a device it cannot open.
func checkExclusive(string) error { return nil }

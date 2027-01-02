//go:build windows && cgo

package gst

import (
	"os"
	"path/filepath"
)

// useBundledPlugins points GStreamer at the plugins that came with the program,
// and only those, so that another GStreamer on the computer cannot interfere.
// A development build without them uses the environment as it is.
func useBundledPlugins() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Join(filepath.Dir(exe), "gstreamer-1.0")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return
	}
	_ = os.Unsetenv("GST_PLUGIN_PATH")
	_ = os.Unsetenv("GST_PLUGIN_PATH_1_0")
	_ = os.Setenv("GST_PLUGIN_SYSTEM_PATH_1_0", dir)
	if cache, err := os.UserCacheDir(); err == nil {
		cache = filepath.Join(cache, "multistreamer")
		if os.MkdirAll(cache, 0o700) == nil {
			_ = os.Setenv("GST_REGISTRY_1_0", filepath.Join(cache, "gstreamer.bin"))
		}
	}
}

//go:build linux || (windows && cgo)

package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestDoctorReportsAFileItCannotDecode(t *testing.T) {
	rootCmd.SetContext(t.Context())
	var out bytes.Buffer
	missing := t.TempDir() + "/missing.flac"
	if err := doctor(&out, "no-such-yt-dlp", missing); err == nil {
		t.Error("a file that does not exist passed")
	}
	for _, want := range []string{"PROBLEM  missing.flac", "missing  yt-dlp", "FLAC"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

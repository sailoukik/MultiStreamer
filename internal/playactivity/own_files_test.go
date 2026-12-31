package playactivity

import (
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func TestOwnFilesAreNotReported(t *testing.T) {
	if id := reportID(provider.Track{ID: "local:/home/me/a.flac"}); id != "" {
		t.Errorf("would report %q to Apple", id)
	}
	if id := reportID(provider.Track{ID: "111", LocalPath: "/home/me/a.flac"}); id != "111" {
		t.Errorf("reportID = %q, want the Apple song", id)
	}
}

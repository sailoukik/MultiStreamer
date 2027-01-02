//go:build windows && cgo

package local

import (
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/player/gst"
)

type formatGST struct {
	*fakeGST
	bits, rate int
}

func (f formatGST) OutputFormat() (bits, rate int) { return f.bits, f.rate }

func TestWindowsCardsAreFoundByName(t *testing.T) {
	old := listOutputs
	t.Cleanup(func() { listOutputs = old })
	listOutputs = func() []gst.Output {
		return []gst.Output{
			{ID: "{ja11}", Name: "Speakers (FiiO JA11)", Default: true},
			{ID: "{ja11}", Name: "Speakers (FiiO JA11)"}, // the default entry repeats a device
			{ID: "{hd}", Name: "Speakers (Realtek HD Audio)"},
		}
	}
	for _, name := range []string{"JA11", "fiio ja11", "Speakers (FiiO JA11)"} {
		c, err := parseCard(name)
		if err != nil || c.pcm() != "{ja11}" {
			t.Errorf("%q: %+v, %v", name, c, err)
		}
	}
	for _, name := range []string{"", "Speakers", "HDMI"} {
		if c, err := parseCard(name); err == nil {
			t.Errorf("%q found %+v", name, c)
		}
	}
	c, err := defaultCard()
	if err != nil || c.hasVolume() {
		t.Fatalf("%+v, %v", c, err)
	}
	if got := c.running(formatGST{&fakeGST{}, 24, 96000}); got != "FiiO JA11 24/96" {
		t.Errorf("running %q", got)
	}
	if got := c.running(formatGST{&fakeGST{}, 0, 0}); got != "" {
		t.Errorf("closed device runs at %q", got)
	}
}

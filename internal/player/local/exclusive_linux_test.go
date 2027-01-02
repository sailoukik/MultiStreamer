//go:build linux

package local

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type outputGST struct {
	*fakeGST
	log  *[]string
	fail bool
}

func (f outputGST) SetOutput(d string) error {
	*f.log = append(*f.log, "output "+d)
	if f.fail && d != "" {
		return errors.New("busy")
	}
	return nil
}

func fakeCards(t *testing.T) {
	t.Helper()
	old := asoundRoot
	asoundRoot = t.TempDir()
	t.Cleanup(func() { asoundRoot = old })
	sub := filepath.Join(asoundRoot, "card3", "pcm0p", "sub0")
	if err := errors.Join(os.MkdirAll(sub, 0o700), os.Symlink("card3", filepath.Join(asoundRoot, "DAC")),
		os.WriteFile(filepath.Join(sub, "hw_params"), []byte("access: RW_INTERLEAVED\nformat: S24_3LE\nchannels: 2\nrate: 88200 (88200/1)\n"), 0o600),
		os.WriteFile(filepath.Join(asoundRoot, "card3", "usbmixer"), []byte("Control: name=\"Mic Playback Volume\"\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func TestExclusiveTakesAndReturnsTheCard(t *testing.T) {
	fakeCards(t)
	p, fg, ids := gaplessPlayer(t)
	var log []string
	eng := outputGST{fakeGST: fg, log: &log}
	p.gst = eng
	p.reserve = func(n int) (func(), error) {
		if n != 3 {
			t.Errorf("card number %d", n)
		}
		log = append(log, "reserve")
		return func() { log = append(log, "release") }, nil
	}
	want := func(s string) {
		t.Helper()
		if got := strings.Join(log, "|"); got != s {
			t.Errorf("got  %s\nwant %s", got, s)
		}
		log = nil
	}
	fg.mu.Lock()
	fg.pos = 30 * time.Second
	n := len(fg.uris)
	fg.mu.Unlock()

	if err := p.SetExclusive("Gone"); err == nil || len(log) > 0 {
		t.Errorf("missing card: %v, %v", err, log)
	}
	if err := p.SetExclusive("DAC"); err != nil {
		t.Fatal(err)
	}
	want("output |reserve|output hw:CARD=DAC,DEV=0")
	wantPlaying(t, p, ids[0])
	if len(fg.uris) != n+1 {
		t.Errorf("track not continued: %v", fg.uris)
	}
	_ = p.SetExclusive("DAC")
	want("")
	if err := p.SetExclusive(""); err != nil {
		t.Fatal(err)
	}
	want("output |release")

	eng.fail = true
	p.gst = eng
	if err := p.SetExclusive("DAC"); err == nil {
		t.Error("failure not reported")
	}
	want("output |reserve|output hw:CARD=DAC,DEV=0|output |release")
	wantPlaying(t, p, ids[0])
}

func TestCardDetails(t *testing.T) {
	fakeCards(t)
	c := soundCard{id: "DAC"}
	if got := c.running(nil); got != "DAC 24/88.2" {
		t.Errorf("running = %q", got)
	}
	if c.hasVolume() {
		t.Error("a microphone level is not a volume control")
	}
	in, ok := cardFromInspect("id 34, type PipeWire:Interface:Node\n    alsa.device = \"3\"\n    alsa.id = \"JA11\"\n  * node.name = \"x\"\n")
	if !ok || in.String() != "JA11,3" || in.pcm() != "hw:CARD=JA11,DEV=3" {
		t.Errorf("inspect = %v %v", in, ok)
	}
	if _, ok := cardFromInspect("node.name = \"bluez\"\n"); ok {
		t.Error("an output without a card was accepted")
	}
	for _, bad := range []string{"", "../x", "a,b", "a,-1", "a ! filesink"} {
		if _, err := parseCard(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

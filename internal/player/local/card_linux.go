//go:build linux

package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// soundCard is one output of a sound card, named by the card's ID, which unlike
// its number survives replugging.
type soundCard struct {
	id     string
	device int
}

var (
	cardID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	asoundRoot = "/proc/asound"
)

// parseCard reads "JA11" or "JA11,3".
func parseCard(s string) (soundCard, error) {
	id, dev, more := strings.Cut(s, ",")
	c := soundCard{id: id}
	var err error
	if more {
		c.device, err = strconv.Atoi(dev)
	}
	if err != nil || c.device < 0 || !cardID.MatchString(id) {
		return c, fmt.Errorf("%q is not a sound card name", s)
	}
	return c, nil
}

func (c soundCard) String() string {
	if c.device == 0 {
		return c.id
	}
	return c.id + "," + strconv.Itoa(c.device)
}

func (c soundCard) pcm() string { return fmt.Sprintf("hw:CARD=%s,DEV=%d", c.id, c.device) }

func (c soundCard) dir() string { return filepath.Join(asoundRoot, c.id) }

// number returns the card's current number, or an error if it is not connected.
func (c soundCard) number() (int, error) {
	link, err := os.Readlink(c.dir())
	if err == nil {
		var n int
		if n, err = strconv.Atoi(strings.TrimPrefix(filepath.Base(link), "card")); err == nil {
			return n, nil
		}
	}
	return 0, fmt.Errorf("sound card %s is not connected", c.id)
}

// hasVolume reports whether the card is known to have a volume control of its
// own, which keeps its level when the sound server lets go of the card.
func (c soundCard) hasVolume() bool {
	b, _ := os.ReadFile(filepath.Join(c.dir(), "usbmixer"))
	for line := range strings.Lines(string(b)) {
		if strings.Contains(line, "Playback Volume") && !strings.Contains(line, "Mic") {
			return true
		}
	}
	return false
}

// running describes what the hardware is doing now, such as "JA11 24/96", or
// returns "" when the card is closed.
func (c soundCard) running(gstEngine) string {
	b, _ := os.ReadFile(filepath.Join(c.dir(), fmt.Sprintf("pcm%dp", c.device), "sub0", "hw_params"))
	var bits string
	var rate float64
	for line := range strings.Lines(string(b)) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch k {
		case "format":
			bits = strings.TrimLeft(v, "SUFLOAT")
			bits, _, _ = strings.Cut(bits, "_")
		case "rate":
			n, _, _ := strings.Cut(v, " ")
			rate, _ = strconv.ParseFloat(n, 64)
		}
	}
	if bits == "" || rate == 0 {
		return ""
	}
	return c.id + " " + bits + "/" + strconv.FormatFloat(rate/1000, 'f', -1, 64)
}

// defaultCard returns the card behind the sound server's default output.
func defaultCard() (soundCard, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "wpctl", "inspect", "@DEFAULT_AUDIO_SINK@").Output()
	if err == nil {
		if c, ok := cardFromInspect(string(out)); ok {
			return c, nil
		}
	}
	return soundCard{}, errors.New("cannot tell which card is in use; name it, as in :exclusive JA11 (names are in /proc/asound/cards)")
}

func cardFromInspect(s string) (soundCard, bool) {
	var id, dev string
	for line := range strings.Lines(s) {
		k, v, ok := strings.Cut(strings.Trim(line, " *\t\n"), " = ")
		if !ok {
			continue
		}
		switch v = strings.Trim(v, `"`); k {
		case "alsa.id":
			id = v
		case "alsa.device":
			dev = v
		}
	}
	if dev != "" {
		id += "," + dev
	}
	c, err := parseCard(id)
	return c, err == nil
}

// reserveCard asks the sound server to let go of a card, through the protocol
// PipeWire and PulseAudio share for this. Calling release gives it back.
func reserveCard(number int) (release func(), err error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return func() {}, nil //nolint:nilerr // no session bus: no sound server to ask
	}
	name := "org.freedesktop.ReserveDevice1.Audio" + strconv.Itoa(number)
	path := dbus.ObjectPath("/org/freedesktop/ReserveDevice1/Audio" + strconv.Itoa(number))
	fail := func(err error) (func(), error) { _ = conn.Close(); return nil, err }
	if err := conn.Export(reservation{}, path, "org.freedesktop.ReserveDevice1"); err != nil {
		return fail(err)
	}
	const flags = dbus.NameFlagReplaceExisting | dbus.NameFlagDoNotQueue
	reply, err := conn.RequestName(name, flags)
	if err != nil {
		return fail(err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var ok bool
		err := conn.Object(name, path).CallWithContext(ctx, "org.freedesktop.ReserveDevice1.RequestRelease", 0, reservePriority).Store(&ok)
		if err != nil || !ok {
			return fail(errors.New("another program is using the sound card and will not release it"))
		}
		if reply, err = conn.RequestName(name, flags); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			return fail(errors.New("the sound card could not be reserved"))
		}
	}
	return func() {
		_, _ = conn.ReleaseName(name)
		_ = conn.Close()
	}, nil
}

const reservePriority = int32(10) // sound servers use negative ones

// reservation answers other programs that want the card.
type reservation struct{}

// RequestRelease refuses: the card is given back when the user says so.
func (reservation) RequestRelease(int32) (bool, *dbus.Error) { return false, nil }

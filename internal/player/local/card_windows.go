//go:build windows && cgo

package local

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sailoukik/MultiStreamer/internal/player/gst"
)

// soundCard is a WASAPI output, known by the name Windows shows for it.
type soundCard struct {
	id       string // such as "Speakers (FiiO JA11)"
	endpoint string
}

var listOutputs = gst.Outputs

// parseCard finds a connected output by its name or a part of it, such as "JA11".
func parseCard(s string) (soundCard, error) {
	s = strings.TrimSpace(s)
	var found []soundCard
	for _, o := range listOutputs() {
		c := soundCard{id: o.Name, endpoint: o.ID}
		if strings.EqualFold(o.Name, s) {
			return c, nil
		}
		if s != "" && strings.Contains(strings.ToLower(o.Name), strings.ToLower(s)) &&
			(len(found) == 0 || found[0].endpoint != o.ID) {
			found = append(found, c)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return soundCard{}, fmt.Errorf("no connected sound device is called %q; Windows lists them under Settings, System, Sound", s)
	}
	return soundCard{}, fmt.Errorf("%q fits more than one sound device: %s and %s", s, found[0].id, found[1].id)
}

func (c soundCard) String() string { return c.id }

func (c soundCard) pcm() string { return c.endpoint }

// number only matters on Linux.
func (c soundCard) number() (int, error) { return 0, nil }

// hasVolume is false because the Windows volume does not apply to a device that
// is opened exclusively.
func (c soundCard) hasVolume() bool { return false }

// running describes what the device is doing now, such as "FiiO JA11 24/96".
func (c soundCard) running(e gstEngine) string {
	f, ok := e.(interface{ OutputFormat() (bits, rate int) })
	if !ok {
		return ""
	}
	bits, rate := f.OutputFormat()
	if bits == 0 || rate == 0 {
		return ""
	}
	return c.short() + " " + strconv.Itoa(bits) + "/" + strconv.FormatFloat(float64(rate)/1000, 'f', -1, 64)
}

// short is the device's own name, which Windows puts in brackets after its kind.
func (c soundCard) short() string {
	if _, in, ok := strings.Cut(c.id, "("); ok && strings.HasSuffix(in, ")") && len(in) > 1 {
		return strings.TrimSuffix(in, ")")
	}
	return c.id
}

func defaultCard() (soundCard, error) {
	for _, o := range listOutputs() {
		if o.Default {
			return soundCard{id: o.Name, endpoint: o.ID}, nil
		}
	}
	return soundCard{}, errors.New("cannot tell which sound device is in use; name it, as in :exclusive JA11")
}

// reserveCard has nothing to do: Windows takes the device from other programs
// when it is opened exclusively.
func reserveCard(int) (release func(), err error) { return func() {}, nil }

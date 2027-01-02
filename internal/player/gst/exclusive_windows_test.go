//go:build windows && cgo

package gst

import (
	"strings"
	"testing"
)

func TestExclusiveErrorsAreExplained(t *testing.T) {
	if err := exclusiveError(0); err != nil {
		t.Errorf("success gave %v", err)
	}
	for hr, want := range map[uint32]string{
		audclntExclusiveNotAllowed: "Advanced", audclntDeviceInUse: "another program",
		audclntUnsupportedFormat: "no format", 0x80070005: "0x80070005",
	} {
		if err := exclusiveError(hr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%#x gave %v, want %q", hr, err, want)
		}
	}
	if err := checkExclusive("no such device"); err == nil {
		t.Error("a device that does not exist passed")
	}
}

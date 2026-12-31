package local

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func wavHeader(tag, bits, valid uint16, rate uint32) []byte {
	b := []byte("RIFF\x00\x00\x00\x00WAVELIST\x03\x00\x00\x00abc\x00fmt \x28\x00\x00\x00")
	b = binary.LittleEndian.AppendUint16(b, tag)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint32(b, rate)
	b = append(b, 0, 0, 0, 0, 0, 0)
	b = binary.LittleEndian.AppendUint16(b, bits)
	b = append(b, 22, 0)
	b = binary.LittleEndian.AppendUint16(b, valid)
	return append(b, make([]byte, 20)...)
}

func flacHeader(rate, bits uint64) []byte {
	b := append([]byte("fLaC\x80\x00\x00\x22"), make([]byte, 10)...)
	b = binary.BigEndian.AppendUint64(b, rate<<44|1<<41|(bits-1)<<36)
	return append(b, make([]byte, 16)...)
}

func TestReadPCMFormat(t *testing.T) {
	alac, err := os.ReadFile("testdata/alac-24-96.m4a")
	if err != nil {
		t.Fatal(err)
	}
	aiff := append([]byte("FORM\x00\x00\x00\x00AIFFCOMM\x00\x00\x00\x12\x00\x02\x00\x00\x00\x01\x00\x18"),
		0x40, 0x0E, 0xAC, 0x44, 0, 0, 0, 0, 0, 0)
	for _, tc := range []struct {
		path       string
		data       []byte
		rate, bits int
	}{
		{"a.flac", flacHeader(96000, 24), 96000, 24},
		{"a.FLAC", flacHeader(44100, 16), 44100, 16},
		{"a.flac", flacHeader(0, 16), 0, 0},
		{"a.wav", wavHeader(1, 16, 0, 48000), 48000, 16},
		{"a.wav", wavHeader(0xFFFE, 32, 24, 192000), 192000, 24},
		{"a.aiff", aiff, 44100, 24},
		{"a.m4a", alac, 96000, 24},
		{"a.mp3", flacHeader(96000, 24), 0, 0},
	} {
		if r, b := readPCMFormat(bytes.NewReader(tc.data), tc.path); r != tc.rate || b != tc.bits {
			t.Errorf("%s: got %d/%d, want %d/%d", tc.path, r, b, tc.rate, tc.bits)
		}
		for i := range min(len(tc.data), 200) { // truncated files must not panic
			_, _ = readPCMFormat(bytes.NewReader(tc.data[:i]), tc.path)
		}
	}
}

func FuzzReadPCMFormat(f *testing.F) {
	f.Add(flacHeader(96000, 24))
	f.Add(wavHeader(1, 16, 0, 48000))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, p := range []string{"a.flac", "a.wav", "a.aiff", "a.m4a"} {
			if r, b := readPCMFormat(bytes.NewReader(data), p); r < 0 || b < 0 || b > 64 {
				t.Fatalf("%s: implausible format %d/%d", p, r, b)
			}
		}
	})
}

func TestLocalQuality(t *testing.T) {
	for want, tr := range map[string]provider.Track{
		"FLAC 24/96":   {LocalFormat: "FLAC", SampleRate: 96000, BitDepth: 24},
		"FLAC 16/44.1": {LocalFormat: "FLAC", SampleRate: 44100, BitDepth: 16},
		"MP3":          {LocalFormat: "MP3"},
	} {
		if got := tr.LocalQuality(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

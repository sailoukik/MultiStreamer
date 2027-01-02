package local

import (
	"encoding/binary"
	"io"
	"math"
	"path/filepath"
	"strings"
	"time"
)

const maxSampleRate = 1 << 20 // FLAC stores 20 bits; real files stay far below

// readPCMFormat returns the sample rate and bit depth stored in a lossless
// file's headers, or zeros for lossy or unrecognized files.
func readPCMFormat(r io.ReadSeeker, path string) (rate, bits int) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return 0, 0
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		rate, bits = flacFormat(r)
	case ".wav":
		rate, bits = wavFormat(r)
	case ".aiff", ".aif":
		rate, bits = aiffFormat(r)
	case ".m4a":
		rate, bits = alacFormat(r)
	}
	return saneFormat(rate, bits)
}

func saneFormat(rate, bits int) (int, int) {
	if rate <= 0 || rate > maxSampleRate || bits <= 0 || bits > 64 {
		return 0, 0
	}
	return rate, bits
}

func flacFormat(r io.ReadSeeker) (int, int) {
	if skipID3v2(r) != nil {
		return 0, 0
	}
	// "fLaC", a block header, then STREAMINFO, which is always first.
	var b [26]byte
	if _, err := io.ReadFull(r, b[:]); err != nil || string(b[:4]) != "fLaC" || b[4]&0x7f != 0 {
		return 0, 0
	}
	v := binary.BigEndian.Uint64(b[18:26])
	return int(v >> 44), int(v>>36&0x1f) + 1 //nolint:gosec // 20-bit and 5-bit fields
}

func wavFormat(r io.ReadSeeker) (int, int) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || string(hdr[:4]) != "RIFF" || string(hdr[8:]) != "WAVE" {
		return 0, 0
	}
	body := findChunk(r, "fmt ", binary.LittleEndian)
	var f [20]byte
	n, _ := io.ReadFull(body, f[:])
	if n < 16 {
		return 0, 0
	}
	bits := int(binary.LittleEndian.Uint16(f[14:]))
	// WAVE_FORMAT_EXTENSIBLE gives the bits in use, such as 24 stored in 32.
	if n == 20 && binary.LittleEndian.Uint16(f[:]) == 0xFFFE {
		if valid := int(binary.LittleEndian.Uint16(f[18:])); valid > 0 && valid < bits {
			bits = valid
		}
	}
	return int(binary.LittleEndian.Uint32(f[4:])), bits
}

func aiffFormat(r io.ReadSeeker) (int, int) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || string(hdr[:4]) != "FORM" ||
		(string(hdr[8:]) != "AIFF" && string(hdr[8:]) != "AIFC") {
		return 0, 0
	}
	var c [18]byte
	if _, err := io.ReadFull(findChunk(r, "COMM", binary.BigEndian), c[:]); err != nil {
		return 0, 0
	}
	rate := parseIEEE80(c[8:])
	if math.IsNaN(rate) || rate < 1 || rate > maxSampleRate {
		return 0, 0
	}
	return int(rate), int(binary.BigEndian.Uint16(c[6:]))
}

// findChunk returns a reader over the body of the first IFF/RIFF chunk with the
// given ID, or an empty reader.
func findChunk(r io.ReadSeeker, id string, order binary.ByteOrder) io.Reader {
	for range maxMetadataBlocks {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			break
		}
		size := int64(order.Uint32(ch[4:]))
		if string(ch[:4]) == id {
			return io.LimitReader(r, size)
		}
		if _, err := r.Seek(size+size%2, io.SeekCurrent); err != nil {
			break
		}
	}
	return strings.NewReader("")
}

// alacFormat reads the ALACSpecificConfig of the first ALAC track.
func alacFormat(r io.ReadSeeker) (int, int) {
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, 0
	}
	budget := maxMetadataBlocks
	return findALAC(r, 0, end, 0, &budget)
}

func findALAC(r io.ReadSeeker, pos, end int64, depth int, budget *int) (int, int) {
	for ; depth <= maxMP4BoxDepth && *budget > 0 && pos+8 <= end; *budget-- {
		var h [16]byte
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return 0, 0
		}
		if _, err := io.ReadFull(r, h[:8]); err != nil {
			return 0, 0
		}
		size, body := int64(binary.BigEndian.Uint32(h[:])), pos+8
		switch size {
		case 0:
			size = end - pos
		case 1:
			if _, err := io.ReadFull(r, h[8:]); err != nil {
				return 0, 0
			}
			size, body = int64(binary.BigEndian.Uint64(h[8:])), pos+16 //nolint:gosec // range-checked below
		}
		if size < body-pos || size > end-pos {
			return 0, 0
		}
		switch string(h[4:8]) {
		case "moov", "trak", "mdia", "minf", "stbl":
			if rate, bits := findALAC(r, body, pos+size, depth+1, budget); rate > 0 {
				return rate, bits
			}
		case "stsd":
			// 8 bytes of stsd header, a 36-byte audio sample entry, then the
			// "alac" box: 12 bytes of header and the config.
			var b [8 + 36 + 12 + 24]byte
			if _, err := io.ReadFull(r, b[:]); err == nil &&
				string(b[12:16]) == "alac" && string(b[48:52]) == "alac" {
				cfg := b[56:]
				return int(binary.BigEndian.Uint32(cfg[20:])), int(cfg[5])
			}
		}
		pos += size
	}
	return 0, 0
}

const maxBitrate = 1 << 20 // kbps; real files stay far below

// readBitrate returns the average bit rate in kbps, or 0 if it is unknown. It
// leaves out tags at the start of FLAC and MP3 files, where covers are kept.
func readBitrate(f io.ReadSeeker, path string, d time.Duration) int {
	if d < time.Second {
		return 0
	}
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0
	}
	start := int64(0)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		start = flacAudioStart(f)
	case ".mp3":
		if skipID3v2(f) == nil {
			start, _ = f.Seek(0, io.SeekCurrent)
		}
	}
	return saneBitrate(int(math.Round(float64(end-start) * 8 / d.Seconds() / 1000)))
}

func saneBitrate(kbps int) int {
	if kbps < 0 || kbps > maxBitrate {
		return 0
	}
	return kbps
}

// flacAudioStart returns where the metadata of a FLAC file ends, or 0.
func flacAudioStart(r io.ReadSeeker) int64 {
	var b [4]byte
	if skipID3v2(r) != nil {
		return 0
	}
	if _, err := io.ReadFull(r, b[:]); err != nil || string(b[:]) != "fLaC" {
		return 0
	}
	for range maxMetadataBlocks {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0
		}
		pos, err := r.Seek(int64(b[1])<<16|int64(b[2])<<8|int64(b[3]), io.SeekCurrent)
		if err != nil {
			return 0
		}
		if b[0]&0x80 != 0 {
			return pos
		}
	}
	return 0
}

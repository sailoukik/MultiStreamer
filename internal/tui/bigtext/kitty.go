package bigtext

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"strings"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi/kitty"
)

// MaxCols is the widest image, in cells, that placeholders can address.
const MaxCols = 297

const chunkSize = 4096

// Supported reports whether the terminal can show images inside text cells.
// Inside tmux or screen the images would never reach it.
func Supported(getenv func(string) string, profile colorprofile.Profile) bool {
	if profile != colorprofile.TrueColor || getenv("TMUX") != "" || getenv("STY") != "" {
		return false // the image number travels as a 24-bit colour
	}
	term := getenv("TERM")
	return strings.Contains(term, "kitty") || strings.Contains(term, "ghostty")
}

// Send returns the sequence that stores img in the terminal under id, to be shown
// over cols by rows cells wherever [Cells] is printed. It replaces an older image
// with the same id.
func Send(id, cols, rows int, img *image.NRGBA) string {
	var packed bytes.Buffer
	z, _ := zlib.NewWriterLevel(&packed, zlib.BestSpeed)
	_, _ = z.Write(img.Pix)
	_ = z.Close()
	data := base64.StdEncoding.EncodeToString(packed.Bytes())

	var sb strings.Builder
	sb.Grow(len(data) + len(data)/chunkSize*16 + 96)
	for first := true; first || data != ""; first = false {
		n := min(len(data), chunkSize)
		more := 0
		if n < len(data) {
			more = 1
		}
		sb.WriteString("\x1b_G")
		if first {
			fmt.Fprintf(&sb, "a=T,U=1,q=2,f=32,o=z,i=%d,s=%d,v=%d,c=%d,r=%d,",
				id, img.Rect.Dx(), img.Rect.Dy(), cols, rows)
		}
		fmt.Fprintf(&sb, "m=%d;%s\x1b\\", more, data[:n])
		data = data[n:]
	}
	return sb.String()
}

// Delete returns the sequence that frees an image.
func Delete(id int) string { return fmt.Sprintf("\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", id) }

// Cells returns the text that shows one row of an image. Every cell names its own
// place in the image, so cells can be repainted one at a time.
func Cells(id, cols, row int) string {
	var sb strings.Builder
	sb.Grow(24 + cols*8)
	fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
	for c := range min(cols, MaxCols) {
		sb.WriteRune(kitty.Placeholder)
		sb.WriteRune(kitty.Diacritic(row))
		sb.WriteRune(kitty.Diacritic(c))
	}
	sb.WriteString("\x1b[m")
	return sb.String()
}

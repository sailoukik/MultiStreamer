package bigtext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
)

// maxFontBytes keeps a mistaken match from being read into memory.
const maxFontBytes = 64 << 20

// Load opens the system's bold sans-serif font. It fails without fontconfig.
var Load = sync.OnceValues(func() (*Font, error) {
	faces := &fontconfig{missing: map[rune]bool{}}
	face, err := openMatch("")
	if err != nil {
		return nil, err
	}
	faces.loaded = []*font.Face{face}
	return &Font{faces: faces}, nil
})

// fontconfig finds a font for each character by asking fc-match, which answers
// from the system's own index. Scanning the fonts here instead can take half a
// minute on a machine with many of them.
type fontconfig struct {
	loaded  []*font.Face  // the first is the main font
	missing map[rune]bool // blocks of 256 characters no installed font covers
}

// ResolveFace implements shaping.Fontmap.
func (f *fontconfig) ResolveFace(r rune) *font.Face {
	for _, face := range f.loaded {
		if _, ok := face.NominalGlyph(r); ok {
			return face
		}
	}
	if !f.missing[r>>8] {
		if face, err := openMatch(fmt.Sprintf(":charset=%x", r)); err == nil {
			if _, ok := face.NominalGlyph(r); ok {
				f.loaded = append(f.loaded, face)
				return face
			}
		}
		f.missing[r>>8] = true
	}
	return f.loaded[0]
}

func openMatch(extra string) (*font.Face, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	//nolint:gosec // G204: extra is empty or a character number.
	out, err := exec.CommandContext(ctx, "fc-match", "-f", "%{file}\n%{index}", "Inter,Noto Sans,sans:bold"+extra).Output()
	if err != nil {
		return nil, err
	}
	path, index, _ := strings.Cut(string(out), "\n")
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxFontBytes {
		return nil, errors.New("font file too large")
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path comes from fontconfig.
	if err != nil {
		return nil, err
	}
	faces, err := font.ParseTTC(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(index))
	n &= 0xffff // the upper half names a preset of a variable font
	if n >= len(faces) {
		return nil, errors.New("no such font in the file")
	}
	faces[n].SetVariations([]font.Variation{{Tag: opentype.MustNewTag("wght"), Value: 700}})
	return faces[n], nil
}

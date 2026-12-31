package bigtext

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"image/color"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func testFont(t *testing.T) *Font {
	t.Helper()
	f, err := Load()
	if err != nil {
		t.Skipf("no system fonts: %v", err)
	}
	return f
}

func TestLayoutWrapsAndMapsWords(t *testing.T) {
	f := testFont(t)
	words := []string{"Tick", "ing ", "away ", "the ", "moments ", "that ", "make ", "up ", "a ", "day"}
	one := f.Layout(words, 100_000, 60)
	if one.Rows() != 1 || one.H != 60 {
		t.Fatalf("rows = %d, height = %d", one.Rows(), one.H)
	}
	text := f.Layout(words, one.W/2, 60)
	if text.Rows() < 2 || text.W > one.W/2 {
		t.Fatalf("rows = %d, width = %d of %d", text.Rows(), text.W, one.W/2)
	}
	seen := map[int]bool{}
	last := -1
	for r := range text.Rows() {
		for x := range text.W {
			if w := text.WordAt(x, r*60+30); w >= 0 {
				if w < last {
					t.Fatalf("word %d comes after %d", w, last)
				}
				last = w
				seen[w] = true
			}
		}
	}
	if len(seen) != len(words) {
		t.Errorf("only words %v can be clicked", seen)
	}
	for i := range words {
		if from, to := text.WordSpan(i); from >= to {
			t.Errorf("word %d spans %v to %v", i, from, to)
		}
	}
	if text.WordAt(-1, 0) != -1 || text.WordAt(0, 60*text.Rows()) != -1 || text.WordAt(1<<20, 0) != -1 {
		t.Error("a word was found beside the text")
	}
	for _, odd := range [][]string{nil, {""}, {" "}, {"\u0301"}, {"\U0001f600"}} {
		if e := f.Layout(odd, 100, 60); e.Rows() > 0 {
			f.Draw(e, 0, 100, 60, color.White, Shade{Lit: 1})
		}
	}
}

func TestDrawLightsUpToTheFront(t *testing.T) {
	f := testFont(t)
	text := f.Layout([]string{"mmmm ", "mmmm"}, 100_000, 60)
	_, front := text.WordSpan(0)
	img := f.Draw(text, 0, text.W, 60, color.White, Shade{Lit: 1, Dim: 0.2, Front: front})
	brightest := func(x0, x1 int) (m uint8) {
		for x := x0; x < x1; x++ {
			for y := range 60 {
				m = max(m, img.NRGBAAt(x, y).A)
			}
		}
		return m
	}
	if l, r := brightest(0, text.W/4), brightest(text.W*3/4, text.W); l != 255 || r != 51 {
		t.Errorf("opacity left %d, right %d; want 255 and 51", l, r)
	}
}

func TestRightToLeft(t *testing.T) {
	f := testFont(t)
	text := f.Layout([]string{"שלום ", "עולם"}, 1000, 60)
	if first := text.WordAt(990, 30); first != 0 {
		t.Errorf("the first word must be at the right edge, found %d", first)
	}
}

func TestSendAndCells(t *testing.T) {
	f := testFont(t)
	text := f.Layout([]string{"Hello there, large world"}, 2000, 90)
	img := f.Draw(text, 0, text.W, 90, color.White, Shade{Lit: 1, Dim: 1})
	out := Send(0x560102, 40, 4, img)
	parts := regexp.MustCompile(`\x1b_G([^;]*);([^\x1b]*)\x1b\\`).FindAllStringSubmatch(out, -1)
	if len(parts) < 2 || !strings.Contains(parts[0][1], "U=1") || !strings.Contains(parts[0][1], "i=5636354,") {
		t.Fatalf("%d parts, first %q", len(parts), parts[0][1])
	}
	var data strings.Builder
	for i, p := range parts {
		if len(p[2]) > chunkSize || strings.HasSuffix(p[1], "m=0") != (i == len(parts)-1) {
			t.Errorf("part %d: %q with %d bytes", i, p[1], len(p[2]))
		}
		data.WriteString(p[2])
	}
	raw, err := base64.StdEncoding.DecodeString(data.String())
	if err != nil {
		t.Fatal(err)
	}
	z, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(z); err != nil || !bytes.Equal(got, img.Pix) {
		t.Errorf("image does not survive packing: %v", err)
	}
	if w := ansi.StringWidth(Cells(0x560102, 40, 3)); w != 40 {
		t.Errorf("cells are %d wide, want 40", w)
	}
}

func TestSupported(t *testing.T) {
	for _, tc := range []struct {
		env     map[string]string
		profile colorprofile.Profile
		want    bool
	}{
		{map[string]string{"TERM": "xterm-kitty"}, colorprofile.TrueColor, true},
		{map[string]string{"TERM": "xterm-ghostty"}, colorprofile.TrueColor, true},
		{map[string]string{"TERM": "xterm-kitty"}, colorprofile.ANSI256, false},
		{map[string]string{"TERM": "xterm-kitty", "TMUX": "x"}, colorprofile.TrueColor, false},
		{map[string]string{"TERM": "foot"}, colorprofile.TrueColor, false},
	} {
		if got := Supported(func(k string) string { return tc.env[k] }, tc.profile); got != tc.want {
			t.Errorf("%v %v: %v", tc.env, tc.profile, got)
		}
	}
}

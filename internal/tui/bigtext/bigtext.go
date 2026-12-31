// Package bigtext draws text larger than the terminal's own font, as images that
// Kitty-compatible terminals show inside ordinary character cells.
package bigtext

import (
	"image"
	"image/color"
	"math"
	"sort"
	"unicode"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Font lays out and draws text with the system's bold sans-serif fonts, picking
// another font for characters the first one lacks. Not safe for concurrent use.
type Font struct {
	faces  shaping.Fontmap
	shaper shaping.HarfbuzzShaper
	split  shaping.Segmenter
	wrap   shaping.LineWrapper
	raster vector.Rasterizer
}

// Text is a laid-out paragraph. Distances run along the text in reading order,
// across rows, in pixels.
type Text struct {
	W, H int // size of the drawn area in pixels
	rows []row
	// words holds the distance at which each word starts, plus the total length.
	words []float32
	size  float32
	rowH  int
	mask  *image.Alpha
}

type row struct {
	runs  []placedRun
	start float32
	dist  []float32 // distance at each pixel column; NaN beside the text
}

type placedRun struct {
	out shaping.Output
	x   float32
}

type cluster struct {
	rune   int
	x0, x1 float32
	rtl    bool
}

// Layout breaks the words, which carry their own spaces, into rows at most width
// pixels wide and rowH pixels high.
func (f *Font) Layout(words []string, width, rowH int) *Text {
	size := float32(rowH) * 0.74
	t := &Text{size: size, rowH: rowH}
	var text []rune
	starts := make([]int, len(words))
	for i, w := range words {
		starts[i] = len(text)
		text = append(text, []rune(w)...)
	}
	if len(text) == 0 || width <= 0 || rowH <= 0 {
		t.words = make([]float32, len(words)+1)
		return t
	}

	dir := direction(text)
	in := shaping.Input{
		Text: text, RunEnd: len(text), Direction: dir,
		Size: fixed.Int26_6(size * 64), Language: language.DefaultLanguage(),
	}
	var runs []shaping.Output
	for _, part := range f.split.Split(in, f.faces) {
		runs = append(runs, f.shaper.Shape(part))
	}
	lines, _ := f.wrap.WrapParagraph(shaping.WrapConfig{Direction: dir}, width, text, shaping.NewSliceIterator(runs))

	runeDist := make([]float32, len(text)+1)
	for i := range runeDist {
		runeDist[i] = -1
	}
	var dist float32
	for _, line := range lines {
		dist = t.addRow(line, dir, width, dist, runeDist)
	}
	// Runes inside a cluster have no position of their own: use the next one.
	runeDist[len(text)] = dist
	for i := len(text) - 1; i >= 0; i-- {
		if runeDist[i] < 0 {
			runeDist[i] = runeDist[i+1]
		}
	}
	for _, s := range starts {
		t.words = append(t.words, runeDist[s])
	}
	t.words = append(t.words, dist)
	t.H = len(t.rows) * rowH
	return t
}

func (t *Text) addRow(line shaping.Line, dir di.Direction, width int, dist float32, runeDist []float32) float32 {
	sort.SliceStable(line, func(a, b int) bool { return line[a].VisualIndex < line[b].VisualIndex })
	var x float32
	if dir == di.DirectionRTL {
		for _, run := range line {
			x -= px(run.Advance)
		}
		x = max(0, x+float32(width))
	}
	r := row{start: dist}
	var clusters []cluster
	for _, run := range line {
		r.runs = append(r.runs, placedRun{run, x})
		for _, g := range run.Glyphs {
			adv := px(g.Advance)
			if n := len(clusters); n > 0 && clusters[n-1].rune == g.TextIndex() {
				clusters[n-1].x1 += adv
			} else {
				clusters = append(clusters, cluster{g.TextIndex(), x, x + adv, run.Direction == di.DirectionRTL})
			}
			x += adv
		}
	}
	r.dist = make([]float32, min(width, int(math.Ceil(float64(x)))))
	for i := range r.dist {
		r.dist[i] = float32(math.NaN())
	}
	sort.SliceStable(clusters, func(a, b int) bool { return clusters[a].rune < clusters[b].rune })
	for _, c := range clusters {
		runeDist[c.rune] = dist
		for i := max(0, int(c.x0)); i < len(r.dist) && float32(i) < c.x1; i++ {
			into := float32(i) - c.x0
			if c.rtl {
				into = c.x1 - float32(i)
			}
			r.dist[i] = dist + max(0, into)
		}
		dist += c.x1 - c.x0
	}
	t.W = max(t.W, len(r.dist))
	t.rows = append(t.rows, r)
	return dist
}

func px(v fixed.Int26_6) float32 { return float32(v) / 64 }

func direction(text []rune) di.Direction {
	for _, r := range text {
		if unicode.In(r, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana) {
			return di.DirectionRTL
		}
		if unicode.IsLetter(r) {
			break
		}
	}
	return di.DirectionLTR
}

// Edge is the width of the soft edge between lit and dim text.
func (t *Text) Edge() float32 { return t.size * 0.7 }

// Rows is how many rows the text takes.
func (t *Text) Rows() int { return len(t.rows) }

// WordSpan returns the distances at which word i starts and ends.
func (t *Text) WordSpan(i int) (from, to float32) { return t.words[i], t.words[i+1] }

// WordAt returns the word drawn at a pixel, or -1 beside the text.
func (t *Text) WordAt(x, y int) int {
	if t.rowH == 0 || y < 0 || y/t.rowH >= len(t.rows) {
		return -1
	}
	dist := t.rows[y/t.rowH].dist
	if x < 0 || x >= len(dist) || math.IsNaN(float64(dist[x])) {
		return -1
	}
	for i := len(t.words) - 2; i >= 0; i-- {
		if t.words[i] <= dist[x] && t.words[i] < t.words[i+1] {
			return i
		}
	}
	return -1
}

// Shade says how strongly to draw text: Lit up to the distance Front, Dim after
// it, with a soft edge. Both are opacities from 0 to 1.
type Shade struct {
	Lit, Dim float32
	Front    float32
}

// Draw renders one row of t on a transparent image of w by h pixels.
func (f *Font) Draw(t *Text, ri, w, h int, c color.Color, s Shade) *image.NRGBA {
	if t.mask == nil {
		t.mask = f.rasterize(t)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	base := color.NRGBAModel.Convert(c).(color.NRGBA)
	soft := t.Edge()
	dist := t.rows[ri].dist
	top := ri * t.rowH
	rows := min(h, t.mask.Rect.Max.Y-top)
	for x := range min(w, t.mask.Rect.Max.X) {
		level := s.Dim
		if s.Lit != s.Dim && len(dist) > 0 {
			d := dist[min(x, len(dist)-1)]
			if !math.IsNaN(float64(d)) {
				level += (s.Lit - s.Dim) * min(1, max(0, (s.Front-d)/soft+0.5))
			}
		}
		for y := range rows {
			a := t.mask.Pix[(top+y)*t.mask.Stride+x]
			if a == 0 {
				continue
			}
			p := img.Pix[y*img.Stride+4*x:]
			p[0], p[1], p[2] = base.R, base.G, base.B
			p[3] = uint8(float32(a)*level + 0.5)
		}
	}
	return img
}

// RowSpan returns the distances at which row i starts and ends.
func (t *Text) RowSpan(i int) (from, to float32) {
	if i+1 < len(t.rows) {
		return t.rows[i].start, t.rows[i+1].start
	}
	return t.rows[i].start, t.words[len(t.words)-1]
}

func (f *Font) rasterize(t *Text) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, max(1, t.W), t.H+t.rowH/3))
	for ri, r := range t.rows {
		// Rows overlap a little so that tall scripts are not cut off.
		area := image.Rect(0, ri*t.rowH, mask.Rect.Max.X, min(mask.Rect.Max.Y, (ri+1)*t.rowH+t.rowH/3))
		f.raster.Reset(area.Dx(), area.Dy())
		baseline := float32(t.rowH) * 0.76
		for _, run := range r.runs {
			x := run.x
			scale := t.size / float32(run.out.Face.Upem())
			for _, g := range run.out.Glyphs {
				f.addGlyph(run.out.Face, g, x+px(g.XOffset), baseline-px(g.YOffset), scale)
				x += px(g.Advance)
			}
		}
		f.raster.Draw(mask, area, image.Opaque, image.Point{})
	}
	return mask
}

// addGlyph adds a glyph's outline. Bitmap glyphs such as emoji are left blank.
func (f *Font) addGlyph(face *font.Face, g shaping.Glyph, x, y, scale float32) {
	o, ok := face.GlyphData(g.GlyphID).(font.GlyphOutline)
	if !ok {
		return
	}
	at := func(p opentype.SegmentPoint) (float32, float32) { return x + p.X*scale, y - p.Y*scale }
	for _, s := range o.Segments {
		ax, ay := at(s.Args[0])
		switch s.Op {
		case opentype.SegmentOpMoveTo:
			f.raster.ClosePath()
			f.raster.MoveTo(ax, ay)
		case opentype.SegmentOpLineTo:
			f.raster.LineTo(ax, ay)
		case opentype.SegmentOpQuadTo:
			bx, by := at(s.Args[1])
			f.raster.QuadTo(ax, ay, bx, by)
		case opentype.SegmentOpCubeTo:
			bx, by := at(s.Args[1])
			cx, cy := at(s.Args[2])
			f.raster.CubeTo(ax, ay, bx, by, cx, cy)
		}
	}
	f.raster.ClosePath()
}

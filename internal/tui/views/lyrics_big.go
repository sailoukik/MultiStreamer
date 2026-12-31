package views

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/lyrics"
	"github.com/sailoukik/MultiStreamer/internal/tui/bigtext"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
)

const (
	bigFirstID  = 0x560000 // start of our image numbers in the terminal
	bigMaxRows  = 16       // rows of large text per line; each is an image of its own
	bigDim      = 0.17     // opacity of lines that are not being sung
	bigGapDim   = 0.07     // the same for the dots of a pause
	bigSelected = 0.50     // opacity of the line the user scrolled to
	bigPlain    = 0.90     // opacity of lyrics without timings
	bigFade     = 300 * time.Millisecond
	bigResume   = 6 * time.Second // idle time after which scrolling follows the song again
)

// bigLyrics draws the lyrics in large type. Each row of text is one image, sent
// again only when its look changes; scrolling just moves the cells that show it.
type bigLyrics struct {
	scale        int // terminal rows per row of large text
	font         *bigtext.Font
	cellW, cellH float64
	width        int
	height       int
	blocks       []bigBlock
	total        int     // height of all blocks in rows
	y            float64 // first visible row
	placed       bool    // whether y was set for these lyrics
	shownY       int
	idle         time.Duration
	sent         map[int]string // look of each image the terminal holds
	stale        []int          // images to free
	moving       bool           // whether the next frame would differ even if the song stood still
}

type bigBlock struct {
	text       *bigtext.Text
	top        int
	rows, cols int
	glow       float64 // 0 = resting, 1 = being sung
}

// EnableBig switches to large type for a terminal with the given cell size in
// pixels, or back to the terminal's font when font is nil.
func (l *LyricsModel) EnableBig(font *bigtext.Font, cellW, cellH float64) {
	switch {
	case font == nil || cellW < 1 || cellH < 1:
		l.big = nil
	case l.big != nil:
		l.ResizeCells(cellW, cellH)
		return
	default:
		l.big = &bigLyrics{font: font, cellW: cellW, cellH: cellH, sent: map[int]string{}}
	}
	l.layoutBig()
	l.invalidateView()
}

// ResizeCells redraws the large lyrics for a new cell size in pixels.
func (l *LyricsModel) ResizeCells(w, h float64) {
	if l.big == nil || w < 1 || h < 1 || (w == l.big.cellW && h == l.big.cellH) {
		return
	}
	l.big.cellW, l.big.cellH = w, h
	l.layoutBig()
	l.invalidateView()
}

// Big reports whether large type is on.
func (l *LyricsModel) Big() bool { return l.big != nil }

// bigScale is how many terminal rows one row of large text takes.
func bigScale(width, height int) int { return max(2, min(4, height/6, width/26)) }

func (l *LyricsModel) layoutBig() {
	b := l.big
	if b == nil {
		return
	}
	for i := range b.sent {
		b.stale = append(b.stale, i)
	}
	clear(b.sent)
	b.moving = true
	b.width, b.height = min(l.width, bigtext.MaxCols), l.height
	b.blocks, b.total, b.placed = nil, 0, false
	if b.width <= 0 || b.height <= 0 {
		return
	}
	b.scale = bigScale(b.width, b.height)
	rowH := int(math.Round(float64(b.scale) * b.cellH))
	for _, line := range l.lines {
		words := []string{line.Text}
		if len(line.Words) > 0 {
			words = words[:0]
			for _, w := range line.Words {
				words = append(words, w.Text)
			}
		}
		t := b.font.Layout(words, int(float64(b.width)*b.cellW), rowH)
		block := bigBlock{text: t, top: b.total}
		if t.Rows() > 0 {
			// The row below belongs to the image too, for the tails of low letters.
			block.rows = min(bigMaxRows, t.Rows())*b.scale + 1
			block.cols = min(b.width, int(math.Ceil(float64(t.W)/b.cellW)))
		} else {
			block.rows = 1
		}
		b.blocks = append(b.blocks, block)
		b.total += block.rows
	}
}

func (bl *bigBlock) textRows(scale int) int { return (bl.rows - 1) / scale }

func (b *bigLyrics) hit(x, y int) (line, word int) {
	y += b.shownY
	for i, bl := range b.blocks {
		if y >= bl.top && y < bl.top+bl.rows {
			if bl.cols == 0 {
				return -1, -1
			}
			return i, bl.text.WordAt(int((float64(x)+0.5)*b.cellW), int((float64(y-bl.top)+0.5)*b.cellH))
		}
	}
	return -1, -1
}

func (b *bigLyrics) view() string {
	lines := make([]string, 0, b.height)
	for i, bl := range b.blocks {
		for r := range bl.rows {
			if at := bl.top + r - b.shownY; at < 0 || at >= b.height {
				continue
			}
			if bl.cols == 0 {
				lines = append(lines, "")
				continue
			}
			row := min(r/b.scale, bl.textRows(b.scale)-1)
			lines = append(lines, bigtext.Cells(bigFirstID+i*bigMaxRows+row, bl.cols, r-row*b.scale))
		}
	}
	return strings.Join(lines, "\n")
}

// Synced reports whether lyrics with timings are shown.
func (l *LyricsModel) Synced() bool { return l.synced && len(l.lines) > 0 }

// Unsettled reports whether the large lyrics have changes to show.
func (l *LyricsModel) Unsettled() bool { return l.big != nil && l.big.moving }

// HoldsImages reports whether the terminal keeps images for the large lyrics.
func (l *LyricsModel) HoldsImages() bool {
	return l.big != nil && len(l.big.sent)+len(l.big.stale) > 0
}

// FreeImages returns the sequence that removes them. They are sent again by the
// next Frame.
func (l *LyricsModel) FreeImages() string {
	b := l.big
	if b == nil {
		return ""
	}
	for i := range b.sent {
		b.stale = append(b.stale, i)
	}
	clear(b.sent)
	b.moving = true
	return b.free()
}

func (b *bigLyrics) free() string {
	var sb strings.Builder
	for _, i := range b.stale {
		sb.WriteString(bigtext.Delete(bigFirstID + i))
	}
	b.stale = b.stale[:0]
	return sb.String()
}

// Frame advances the large lyrics by dt and returns what to send to the terminal.
func (l *LyricsModel) Frame(dt time.Duration, playing bool) string {
	b := l.big
	if b == nil {
		return ""
	}
	if l.follow || !l.synced || !playing {
		b.idle = 0
	} else if b.idle += dt; b.idle >= bigResume {
		l.Back()
	}
	var sb strings.Builder
	sb.WriteString(b.free())
	b.moving = false
	if len(b.blocks) == 0 {
		return sb.String()
	}
	b.moving = l.glide(dt)
	step := float64(dt) / float64(bigFade)
	for i := range b.blocks {
		bl := &b.blocks[i]
		want := 0.0
		if l.synced && i == l.currentIdx {
			want = 1
		}
		if bl.glow != want {
			b.moving = true
			bl.glow += max(-step, min(step, want-bl.glow))
		}
		if bl.cols > 0 {
			l.drawBlock(&sb, i)
		}
	}
	if sb.Len() == 0 {
		return ""
	}
	// Synchronized output: the terminal shows all of it at once, without flicker.
	return "\x1b[?2026h" + sb.String() + "\x1b[?2026l"
}

// drawBlock sends the images of line i whose look changed, and frees those out of view.
func (l *LyricsModel) drawBlock(sb *strings.Builder, i int) {
	b := l.big
	bl := &b.blocks[i]
	n := bl.textRows(b.scale)
	shade := l.shade(i)
	for r := range n {
		id, top, rows := i*bigMaxRows+r, bl.top+r*b.scale, b.scale
		if r == n-1 {
			rows++
		}
		if top >= b.shownY+b.height || top+rows <= b.shownY {
			if _, held := b.sent[id]; held {
				sb.WriteString(bigtext.Delete(bigFirstID + id))
				delete(b.sent, id)
			}
			continue
		}
		s := shade
		from, to := bl.text.RowSpan(r)
		s.Front = max(from-bl.text.Edge(), min(to+bl.text.Edge(), s.Front)) // rows away from the front stay the same
		look := fmt.Sprintf("%.2f %.2f %.0f %v", s.Lit, s.Dim, s.Front, styles.ColorFg)
		if b.sent[id] == look {
			continue
		}
		b.sent[id] = look
		img := b.font.Draw(bl.text, r, int(math.Round(float64(bl.cols)*b.cellW)),
			int(math.Round(float64(rows)*b.cellH)), bigColor(), s)
		sb.WriteString(bigtext.Send(bigFirstID+id, bl.cols, rows, img))
	}
}

// bigColor is the theme's text colour, moved most of the way to white (or to black
// on light themes) so that the words being sung stand out.
func bigColor() color.Color {
	if styles.ColorFg == nil {
		return color.White
	}
	c := color.NRGBAModel.Convert(styles.ColorFg).(color.NRGBA)
	end := 0.0
	if int(c.R)+int(c.G)+int(c.B) > 3*128 {
		end = 255
	}
	mix := func(v uint8) uint8 { return uint8(0.3*float64(v) + 0.7*end) }
	return color.NRGBA{R: mix(c.R), G: mix(c.G), B: mix(c.B), A: 255}
}

// glide moves the view toward the line being sung, or the one scrolled to.
func (l *LyricsModel) glide(dt time.Duration) (moving bool) {
	b := l.big
	if !l.synced {
		// Stop where the last line is at the bottom.
		for l.scroll > 0 && b.blocks[l.scroll-1].top >= b.total-b.height {
			l.scroll--
		}
	}
	focus := l.scroll
	if l.synced {
		focus = l.currentIdx
		if !l.follow {
			focus = l.cursor
		}
	}
	focus = max(0, min(focus, len(b.blocks)-1))
	target := float64(b.blocks[focus].top)
	if l.synced {
		target -= float64(max(0, b.height-b.blocks[focus].rows) / 3)
	}
	target = max(0, target)
	if !b.placed {
		b.placed = true
		b.y = target
	}
	b.y += (target - b.y) * min(1, dt.Seconds()*10)
	if math.Abs(target-b.y) < 0.4 {
		b.y = target
	}
	if y := int(math.Round(b.y)); y != b.shownY {
		b.shownY = y
		l.invalidateView()
	}
	return b.y != target
}

func (l *LyricsModel) shade(i int) bigtext.Shade {
	bl := &l.big.blocks[i]
	dim := bigDim
	if l.lines[i].Text == lyrics.GapText {
		dim = bigGapDim
	}
	switch {
	case !l.synced:
		return even(bigPlain)
	case bl.glow == 0 && !l.follow && i == l.cursor:
		return even(bigSelected)
	case bl.glow == 0:
		return even(dim)
	}
	lit := dim + (1-dim)*bl.glow
	words := l.lines[i].Words
	if len(words) == 0 || i != l.currentIdx {
		return even(lit)
	}
	return bigtext.Shade{Lit: float32(lit), Dim: float32(dim), Front: front(bl.text, words, l.lineEnd(i), l.pos)}
}

func even(level float64) bigtext.Shade {
	return bigtext.Shade{Lit: float32(level), Dim: float32(level)}
}

// lineEnd is when the last word of line i is over, as far as is known.
func (l *LyricsModel) lineEnd(i int) time.Duration {
	line := l.lines[i]
	last := line.Words[len(line.Words)-1].Start
	end := line.End
	if end <= last {
		end = last + 500*time.Millisecond
	}
	if i+1 < len(l.lines) && l.lines[i+1].Start > last {
		end = min(end, l.lines[i+1].Start)
	}
	return end
}

// front returns how far along the text the singer is at pos.
func front(t *bigtext.Text, words []lyrics.Word, end, pos time.Duration) float32 {
	for i, w := range words {
		until := end
		if i+1 < len(words) {
			until = words[i+1].Start
		}
		from, to := t.WordSpan(i)
		if i == len(words)-1 {
			to += t.Edge() // so that the soft edge is past the text at the end
		}
		if pos < w.Start {
			return from
		}
		if pos < until {
			return from + (to-from)*float32(pos-w.Start)/float32(until-w.Start)
		}
	}
	return math.MaxFloat32
}

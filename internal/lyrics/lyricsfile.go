package lyrics

import (
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	// maxLyricsfileMs rejects timestamps no song can have (10 hours).
	maxLyricsfileMs = 10 * 60 * 60 * 1000
	// minGap is the shortest stretch without singing that gets its own line.
	minGap = 7 * time.Second
	// GapText stands for a stretch without singing.
	GapText = "• • •"
)

// lyricsfile is LRCLIB's YAML format, the only one it offers word timings in.
type lyricsfile struct {
	Lines []struct {
		Text    string `yaml:"text"`
		StartMs int64  `yaml:"start_ms"`
		EndMs   int64  `yaml:"end_ms"`
		Words   []struct {
			Text    string `yaml:"text"`
			StartMs int64  `yaml:"start_ms"`
		} `yaml:"words"`
	} `yaml:"lines"`
}

// parseLyricsfile returns the timed lines of a Lyricsfile, or nil if it has none.
func parseLyricsfile(src string) []Line {
	var f lyricsfile
	if err := yaml.Unmarshal([]byte(src), &f); err != nil {
		return nil
	}
	lines := make([]Line, 0, len(f.Lines))
	for _, l := range f.Lines {
		if !validMs(l.StartMs) || (len(lines) > 0 && ms(l.StartMs) < lines[len(lines)-1].Start) {
			return nil // not a usable timeline
		}
		line := Line{Start: ms(l.StartMs), Text: strings.TrimSpace(provider.Clean(l.Text))}
		if validMs(l.EndMs) && l.EndMs > l.StartMs {
			line.End = ms(l.EndMs)
		}
		var text strings.Builder
		prev := l.StartMs
		for _, w := range l.Words {
			t := provider.Clean(w.Text)
			if !validMs(w.StartMs) || t == "" {
				continue
			}
			prev = max(prev, w.StartMs) // a word never starts before the one it follows
			line.Words = append(line.Words, Word{Start: ms(prev), Text: t})
			text.WriteString(t)
		}
		// The words must spell the line, or highlighting would drift from the text.
		if strings.Join(strings.Fields(text.String()), " ") != strings.Join(strings.Fields(line.Text), " ") {
			line.Words = nil
		}
		lines = append(lines, line)
	}
	return lines
}

func validMs(v int64) bool     { return v >= 0 && v <= maxLyricsfileMs }
func ms(v int64) time.Duration { return time.Duration(v) * time.Millisecond }
func gapLine(from, to time.Duration) Line {
	third := (to - from) / 3
	return Line{Start: from, End: to, Text: GapText, Words: []Word{
		{Start: from, Text: "• "}, {Start: from + third, Text: "• "}, {Start: from + 2*third, Text: "•"},
	}}
}

// withGaps replaces blank lines, and long silences between timed lines, with a
// line of dots. Blank lines that last only a moment are dropped.
func withGaps(lines []Line) []Line {
	if !sorted(lines) {
		return lines
	}
	out := make([]Line, 0, len(lines)+4)
	var end time.Duration // when singing last stopped
	known := true         // whether end is a real timestamp
	for _, l := range lines {
		if l.Text == "" {
			if !known {
				end, known = l.Start, true
			}
			continue
		}
		if known && l.Start-end >= minGap {
			out = append(out, gapLine(end, l.Start))
		}
		out = append(out, l)
		end, known = l.End, l.End > 0
	}
	return out
}

func sorted(lines []Line) bool {
	for i := 1; i < len(lines); i++ {
		if lines[i].Start < lines[i-1].Start {
			return false
		}
	}
	return true
}

// WordSynced reports whether any sung line has word timings.
func (r *Result) WordSynced() bool {
	if r == nil || !r.Synced {
		return false
	}
	for _, l := range r.Lines {
		if len(l.Words) > 0 && l.Text != GapText {
			return true
		}
	}
	return false
}

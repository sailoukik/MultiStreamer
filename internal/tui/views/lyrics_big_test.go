package views

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/lyrics"
	"github.com/sailoukik/MultiStreamer/internal/tui/bigtext"
)

func timedLines(n int) *lyrics.Result {
	res := &lyrics.Result{Synced: true}
	for i := range n {
		at := time.Duration(i) * 4 * time.Second
		res.Lines = append(res.Lines, lyrics.Line{Start: at, Text: "one two three", Words: []lyrics.Word{
			{Start: at, Text: "one "}, {Start: at + time.Second, Text: "two "}, {Start: at + 2*time.Second, Text: "three"},
		}})
	}
	return res
}

func seekOf(t *testing.T, cmd tea.Cmd) time.Duration {
	t.Helper()
	if cmd == nil {
		t.Fatal("no seek")
	}
	return cmd().(LyricsSeekMsg).Position
}

func TestLyricsClickInTerminalFont(t *testing.T) {
	m := NewLyrics()
	m.SetSize(60, 10)
	res := timedLines(3)
	res.Lines[2].Words = nil
	m.SetLyrics(res, nil)
	for _, tc := range []struct {
		x, y int
		want time.Duration
	}{{0, 1, 4 * time.Second}, {5, 1, 5 * time.Second}, {40, 1, 4 * time.Second}, {5, 2, 8 * time.Second}} {
		if got := seekOf(t, m.Click(tc.x, tc.y)); got != tc.want {
			t.Errorf("click at %d,%d seeks to %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
	if m.Click(0, 7) != nil || m.Click(-1, 0) != nil || m.Click(0, 10) != nil {
		t.Error("a click beside the lyrics must do nothing")
	}
	m.SetLyrics(&lyrics.Result{Lines: []lyrics.Line{{Text: "no times"}}}, nil)
	if m.Click(0, 0) != nil {
		t.Error("lyrics without times cannot seek")
	}
}

func bigModel(t *testing.T, res *lyrics.Result) *LyricsModel {
	t.Helper()
	font, err := bigtext.Load()
	if err != nil {
		t.Skipf("no system fonts: %v", err)
	}
	m := NewLyrics()
	m.SetSize(80, 24)
	m.EnableBig(font, 10, 20)
	m.SetLyrics(res, nil)
	return m
}

func settle(m *LyricsModel) (sent string) {
	for range 200 {
		sent += m.Frame(33*time.Millisecond, true)
		if !m.Unsettled() {
			break
		}
	}
	return sent
}

func TestBigLyricsFollowAndSendOnlyChanges(t *testing.T) {
	m := bigModel(t, timedLines(30))
	m.SetPosition(40500 * time.Millisecond)
	if settle(m) == "" || m.Unsettled() {
		t.Fatal("no images sent, or never settled")
	}
	if got := m.Frame(33*time.Millisecond, true); got != "" {
		t.Errorf("an unchanged frame sent %d bytes", len(got))
	}
	if n := strings.Count(m.View(), "\n") + 1; n > 24 {
		t.Errorf("view has %d rows, panel 24", n)
	}
	bl := m.big.blocks[10]
	if top := bl.top - m.big.shownY; top < 1 || top > 12 {
		t.Errorf("the line being sung is at row %d", top)
	}
	// Half a second later only the image of that one row changes.
	m.SetPosition(41000 * time.Millisecond)
	if got := strings.Count(m.Frame(33*time.Millisecond, true), "a=T"); got != 1 {
		t.Errorf("%d images sent for one moving word, want 1", got)
	}
	// Images out of view are freed, and all of them when the panel closes.
	m.SetPosition(100 * time.Second)
	settle(m)
	if len(m.big.sent) > 12 {
		t.Errorf("%d images held", len(m.big.sent))
	}
	held := len(m.big.sent)
	if got := strings.Count(m.FreeImages(), "a=d"); got != held || m.HoldsImages() {
		t.Errorf("freed %d of %d images", got, held)
	}
	if settle(m) == "" {
		t.Error("images must be sent again when the panel reopens")
	}
}

func TestBigLyricsClickAndScroll(t *testing.T) {
	m := bigModel(t, timedLines(30))
	m.SetPosition(0)
	settle(m)
	bl := m.big.blocks[2]
	from, _ := bl.text.WordSpan(1)
	if got := seekOf(t, m.Click(int(from/10)+2, bl.top+1)); got != 9*time.Second {
		t.Errorf("click on the second word of line 3 seeks to %v, want 9s", got)
	}
	if got := seekOf(t, m.Click(79, m.big.blocks[1].top+1)); got != 4*time.Second {
		t.Errorf("click beside line 2 seeks to %v, want its start", got)
	}
	m.SetPosition(4 * time.Second)
	for range 5 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	settle(m)
	if m.follow || m.cursor != 6 {
		t.Fatalf("follow %v, cursor %d", m.follow, m.cursor)
	}
	for range 200 { // left alone, it follows the song again
		m.Frame(33*time.Millisecond, true)
	}
	if !m.follow {
		t.Error("still not following after 6 seconds")
	}
}

func TestBigLyricsWithoutTimesScrollToTheEnd(t *testing.T) {
	res := &lyrics.Result{}
	for range 40 {
		res.Lines = append(res.Lines, lyrics.Line{Text: "plain words"}, lyrics.Line{})
	}
	m := bigModel(t, res)
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	settle(m)
	if last := m.big.blocks[78]; last.top < m.big.shownY || last.top >= m.big.shownY+24 {
		t.Errorf("last line at row %d, view starts at %d", last.top, m.big.shownY)
	}
	m.SetSize(3, 1)
	settle(m)
	m.SetSize(0, 0)
	settle(m)
	_ = m.View()
}

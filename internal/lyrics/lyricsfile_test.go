package lyrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sampleLyricsfile = `version: '1.0'
metadata:
  title: Song
lines:
- text: Come on, now
  start_ms: 12980
  end_ms: 15970
  words:
  - text: 'Come '
    start_ms: 12980
  - text: 'on, '
    start_ms: 13930
  - text: now
    start_ms: 13900
- text: "It's: yes"
  start_ms: 16500
  end_ms: 18000
  words:
  - text: other
    start_ms: 16500
- text: Late
  start_ms: 30000
plain: |
  Come on, now
`

func TestParseLyricsfile(t *testing.T) {
	lines := parseLyricsfile(sampleLyricsfile)
	if len(lines) != 3 {
		t.Fatalf("lines = %+v", lines)
	}
	w := lines[0].Words
	if len(w) != 3 || w[1].Text != "on, " || w[1].Start != 13930*time.Millisecond {
		t.Errorf("words = %+v", w)
	}
	if w[2].Start != w[1].Start {
		t.Errorf("a word starts before the one it follows: %+v", w)
	}
	if lines[1].Text != "It's: yes" || lines[1].Words != nil {
		t.Errorf("words that do not spell the line must be dropped: %+v", lines[1])
	}
	for _, bad := range []string{"", "lines: [", "lines:\n- text: a\n  start_ms: 9\n- text: b\n  start_ms: 1", "lines:\n- text: a\n  start_ms: -4"} {
		if got := parseLyricsfile(bad); len(got) != 0 {
			t.Errorf("parseLyricsfile(%q) = %+v", bad, got)
		}
	}
}

func TestWithGaps(t *testing.T) {
	texts := func(ls []Line) string {
		var s []string
		for _, l := range ls {
			s = append(s, l.Text)
		}
		return strings.Join(s, "|")
	}
	// Intro of 13 s, 0.5 s pause, 12 s pause.
	got := withGaps(parseLyricsfile(sampleLyricsfile))
	if want := GapText + "|Come on, now|It's: yes|" + GapText + "|Late"; texts(got) != want {
		t.Errorf("got %s, want %s", texts(got), want)
	}
	if g := got[3]; g.Start != 18*time.Second || g.End != 30*time.Second || g.Words[1].Start != 22*time.Second {
		t.Errorf("gap = %+v", g)
	}
	// In LRC only a blank line says that singing stopped.
	lrc, _ := parseLRC("[00:01.00] a\n[00:20.00] b\n[00:22.00]\n[00:23.00] c\n[00:25.00]\n[00:40.00] d\n[00:42.00]")
	if got, want := texts(withGaps(lrc)), "a|b|c|"+GapText+"|d"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFetchPrefersWordSyncedRecordingOfSameLength(t *testing.T) {
	var searches int
	var search string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/get":
			_, _ = w.Write([]byte(`{"id":1,"duration":100,"syncedLyrics":"[00:12.00] Come on, now"}`))
		case "/api/v2/search":
			searches++
			_, _ = w.Write([]byte(search))
		case "/api/get/3":
			_, _ = w.Write([]byte(`{"id":3,"duration":101,"hasWordSync":true,"lyricsfile":"lines:\n- text: Come on\n  start_ms: 1000\n  words:\n  - text: 'Come '\n    start_ms: 1000\n  - text: 'on'\n    start_ms: 1500\n"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	fetch := func() *Result {
		c := NewClient()
		c.baseURL = srv.URL
		res, err := c.Fetch(context.Background(), "A", "Song", "", 100*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	search = `[{"id":2,"trackName":"Song","duration":110,"hasSyncedLyrics":true,"hasWordSync":true},
		{"id":4,"trackName":"Song (Live) Again","duration":100,"hasSyncedLyrics":true,"hasWordSync":true},
		{"id":3,"trackName":"Song (feat. B)","duration":101,"hasSyncedLyrics":true,"hasWordSync":true}]`
	if res := fetch(); !res.WordSynced() || searches != 1 {
		t.Errorf("word-synced version not used: %+v (searches %d)", res, searches)
	}
	search = `[{"id":2,"trackName":"Song","duration":110,"hasSyncedLyrics":true,"hasWordSync":true}]`
	if res := fetch(); res.WordSynced() || !res.Synced || len(res.Lines) != 2 {
		t.Errorf("must keep the exact match when no version fits: %+v", res)
	}
}

func FuzzParseLyricsfile(f *testing.F) {
	f.Add(sampleLyricsfile)
	f.Fuzz(func(_ *testing.T, s string) { _ = withGaps(parseLyricsfile(s)) })
}

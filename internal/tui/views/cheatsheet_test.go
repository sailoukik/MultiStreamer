package views

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func TestReadmeHasTheCheatsheet(t *testing.T) {
	b, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := CheatsheetMarkdown(); !strings.Contains(strings.ReplaceAll(string(b), "\r\n", "\n"), want) {
		t.Errorf("README.md and the cheatsheet in the app differ. README.md should hold:\n%s", want)
	}
}

func TestCheatsheetFitsAndScrolls(t *testing.T) {
	for _, w := range []int{30, 80, 130, 200} {
		c := NewCheatsheet()
		c.SetSize(w, 10)
		for range 20 {
			for line := range strings.SplitSeq(c.View(), "\n") {
				if lipgloss.Width(line) > w {
					t.Fatalf("width %d: %q is too wide", w, line)
				}
			}
			c.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		}
		if !strings.Contains(c.View(), ":spectrum") && w < 128 {
			t.Errorf("width %d: cannot scroll to the end", w)
		}
	}
}

func TestQualityInLists(t *testing.T) {
	hi := provider.Track{Title: "T", Artist: "A", Album: "B", LocalPath: "/x", LocalFormat: "FLAC", BitDepth: 24, SampleRate: 96000, Bitrate: 2903}
	cd := hi
	cd.BitDepth, cd.SampleRate, cd.Bitrate = 16, 44100, 950
	if i := (trackListItem{hi}); !strings.Contains(i.Title(), "HI-RES") || !strings.Contains(i.Description(), "FLAC 24/96 · 2903 kbps") {
		t.Errorf("hi-res: %q, %q", i.Title(), i.Description())
	}
	if i := (trackListItem{cd}); strings.Contains(i.Title(), "HI-RES") || !strings.Contains(i.Description(), "FLAC 16/44.1 · 950 kbps") {
		t.Errorf("CD quality: %q, %q", i.Title(), i.Description())
	}
}

package views

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
)

type shortcut struct{ keys, does string }

type shortcutGroup struct {
	title     string
	shortcuts []shortcut
}

// cheatsheet is shown by the ? key. README.md holds the same list; a test
// compares the two.
var cheatsheet = []shortcutGroup{
	{"Play", []shortcut{
		{"Space", "Play or pause"},
		{"n / p", "Next or previous song"},
		{"← / →", "Back or forward 10 seconds"},
		{"+ / -", "Volume"},
		{"s / r", "Shuffle / repeat"},
		{"f / x", "Love / suggest less"},
	}},
	{"Open", []shortcut{
		{"/", "Search"},
		{"l", "Library"},
		{"q", "Queue"},
		{"y", "Lyrics"},
		{"e", "Equalizer"},
		{"?", "This cheatsheet"},
		{"Esc", "Back or close"},
		{":q", "Quit"},
	}},
	{"Search and library", []shortcut{
		{"Enter", "Play, or open an artist or album"},
		{"Tab", "Add to the queue"},
		{"Shift+Tab", "Play next"},
		{"Ctrl+S", "Search: your files, YouTube Music or everywhere"},
		{"Ctrl+F", "Search: only songs, albums, artists or playlists"},
		{"P", "Library: play the whole list"},
	}},
	{"Queue", []shortcut{
		{"Enter", "Play from here"},
		{"J / K", "Move the song down or up"},
		{"d / c", "Remove the song / clear the queue"},
	}},
	{"Your music folder", []shortcut{
		{"F5", "Find new and removed files"},
		{":organize", "Preview sorting into Artist/Album folders"},
		{":organize on", "Sort it now, and new files as they arrive"},
		{":organize off", "Stop sorting new files"},
		{":organize undo", "Put every moved file back"},
	}},
	{"Sound", []shortcut{
		{":exclusive on", "Play straight to the DAC (Linux)"},
		{":crossfade 5", "Fade between songs for 5 seconds (Linux)"},
		{":replaygain track", "Play songs equally loud (Linux)"},
		{":spectrum", "Spectrum visualizer (Linux)"},
	}},
}

// CheatsheetMarkdown renders the cheatsheet for README.md.
func CheatsheetMarkdown() string {
	var sb strings.Builder
	for _, g := range cheatsheet {
		sb.WriteString("| " + g.title + " | |\n|---|---|\n")
		for _, s := range g.shortcuts {
			sb.WriteString("| `" + strings.ReplaceAll(s.keys, " / ", "` / `") + "` | " + s.does + " |\n")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// CheatsheetModel shows the cheatsheet, in two columns when there is room.
type CheatsheetModel struct{ width, height, scroll int }

func NewCheatsheet() *CheatsheetModel { return &CheatsheetModel{} }

func (c *CheatsheetModel) SetSize(w, h int) { c.width, c.height = w, h }

func (c *CheatsheetModel) Update(msg tea.KeyPressMsg) {
	switch msg.String() {
	case "down", "j":
		c.scroll++
	case "up", "k":
		c.scroll--
	case "pgdown":
		c.scroll += c.height
	case "pgup":
		c.scroll -= c.height
	}
}

func (c *CheatsheetModel) View() string {
	lines := c.lines()
	c.scroll = max(0, min(c.scroll, len(lines)-c.height))
	return strings.Join(lines[c.scroll:min(len(lines), c.scroll+max(1, c.height))], "\n")
}

func (c *CheatsheetModel) lines() []string {
	const keyW, minColumn = 19, 64
	title := lipgloss.NewStyle().Foreground(styles.ColorPrimary).Bold(true)
	text := lipgloss.NewStyle().Foreground(styles.ColorFg)
	render := func(groups []shortcutGroup) []string {
		var out []string
		for _, g := range groups {
			out = append(out, "  "+title.Render(g.title))
			for _, s := range g.shortcuts {
				pad := strings.Repeat(" ", max(1, keyW-lipgloss.Width(s.keys)))
				out = append(out, "  "+styles.KeyName.Render(s.keys)+pad+text.Render(s.does))
			}
			out = append(out, "")
		}
		return out
	}
	if c.width < 2*minColumn {
		out := render(cheatsheet)
		for i := range out {
			out[i] = ansi.Truncate(out[i], max(1, c.width), "…")
		}
		return out
	}
	left, right := render(cheatsheet[:3]), render(cheatsheet[3:])
	col := c.width / 2
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = l + strings.Repeat(" ", max(0, col-lipgloss.Width(l))) + r
	}
	return out
}

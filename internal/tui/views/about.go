package views

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sailoukik/MultiStreamer/internal/openurl"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
	"github.com/sailoukik/MultiStreamer/internal/version"
)

const projectURL = "https://github.com/sailoukik/MultiStreamer"

// AboutModel renders the About information.
type AboutModel struct {
	width  int
	height int
	sized  bool
	status string
}

func NewAbout() *AboutModel {
	return &AboutModel{}
}

func (a *AboutModel) SetSize(w, h int) {
	if a.sized && a.width == w && a.height == h {
		return
	}
	a.sized = true
	a.width = w
	a.height = h
}

func (a *AboutModel) Update(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "enter" {
		a.status = "✓ Opening the project page..."
		return func() tea.Msg {
			_ = openurl.Open(projectURL)
			return nil
		}
	}
	return nil
}

func (a *AboutModel) View() string {
	muted := styles.QueueItemMuted
	normal := lipgloss.NewStyle().Foreground(styles.ColorFg)
	accent := styles.KeyName
	primary := lipgloss.NewStyle().Foreground(styles.ColorPrimary).Bold(true)
	secondary := lipgloss.NewStyle().Foreground(styles.ColorSecondary)

	var sb strings.Builder

	contentLines := []string{
		primary.Render("MultiStreamer ♪"),
		muted.Render(fmt.Sprintf("version %s", version.Version)),
		"",
		normal.Render("Your music files and streaming services in one terminal player."),
		"",
		secondary.Render("made with ❤️ by Sai Loukik"),
		"",
		lipgloss.NewStyle().Foreground(styles.ColorSubtle).Underline(true).Render(projectURL),
		"",
		muted.Render("Press ") + accent.Render("Enter") + muted.Render(" to open the project page in your browser."),
	}

	if a.status != "" {
		contentLines = append(contentLines, "", styles.ControlActive.Render(a.status))
	}

	neededHeight := len(contentLines)
	topPad := max(0, (a.height-neededHeight)/2)

	for range topPad {
		sb.WriteByte('\n')
	}

	for _, line := range contentLines {
		sb.WriteString(centerStrAbout(line, a.width) + "\n")
	}

	return sb.String()
}

func centerStrAbout(s string, width int) string {
	w := lipgloss.Width(s)
	pad := max(0, (width-w)/2)
	return strings.Repeat(" ", pad) + s
}

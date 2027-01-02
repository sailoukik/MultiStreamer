package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/tui/views"
)

// folderCheckInterval is how often the folder is looked at for new files while
// organizing is on.
const folderCheckInterval = 5 * time.Second

// libraryRefreshedMsg reports the end of a refresh or an undo.
type libraryRefreshedMsg struct {
	change LibraryChange
	err    error
	undo   bool
	auto   bool // nobody asked, so say nothing if nothing happened
}

// folderCheckedMsg reports a look at the folder for new files.
type folderCheckedMsg struct{ changed bool }

// folderPreviewMsg carries the answer to :organize.
type folderPreviewMsg struct {
	summary string
	details []string
	err     error
}

func (m *Model) notify(d time.Duration, text string) {
	m.errMsg = text
	m.errExpiry = time.Now().Add(d)
}

// watchFolder looks for new files after a while. The reply starts the next look,
// so only one chain of these runs.
func (m *Model) watchFolder() tea.Cmd {
	folder, cfg := m.folder, m.cfg
	if folder == nil {
		return nil
	}
	return func() tea.Msg {
		time.Sleep(folderCheckInterval)
		return folderCheckedMsg{changed: cfg.GetOrganize() && folder.Changed(context.Background())}
	}
}

func (m *Model) folderChecked(msg folderCheckedMsg) tea.Cmd {
	if !msg.changed || m.refreshing {
		return m.watchFolder()
	}
	return tea.Batch(m.startRefresh(true), m.watchFolder())
}

// refreshLibrary reads the music folder again, so new files show up without a
// restart.
func (m *Model) refreshLibrary() tea.Cmd {
	if m.folder == nil {
		if m.onRescan == nil {
			m.notify(4*time.Second, "no music folder to refresh (set one with --music-dir)")
			return nil
		}
		m.rescanHybrid()
		return nil
	}
	if m.folderBusy() {
		return nil
	}
	m.notify(30*time.Second, "✓ Refreshing the library…")
	return m.startRefresh(false)
}

func (m *Model) folderBusy() bool {
	if m.refreshing {
		m.notify(2*time.Second, "still working on the music folder…")
	}
	return m.refreshing
}

func (m *Model) startRefresh(auto bool) tea.Cmd {
	m.refreshing = true
	folder := m.folder
	return func() tea.Msg {
		change, err := folder.Refresh(context.Background())
		return libraryRefreshedMsg{change: change, err: err, auto: auto}
	}
}

func (m *Model) libraryRefreshed(msg libraryRefreshedMsg) tea.Cmd {
	m.refreshing = false
	c := msg.change
	m.followMoves(c.Moved)
	if c.Notice != "" {
		m.appendLog("[library] " + c.Notice)
	}
	if msg.err != nil {
		m.appendLog(fmt.Sprintf("[library] %v", msg.err))
		m.notify(6*time.Second, "music folder: "+provider.Clean(msg.err.Error()))
		return m.reloadLibraryViews()
	}
	var parts []string
	if c.Added > 0 || c.Removed > 0 {
		parts = append(parts, fmt.Sprintf("%d added, %d removed", c.Added, c.Removed))
	}
	if n := len(c.Moved); n > 0 && !msg.undo {
		parts = append(parts, fmt.Sprintf("%d moved into Artist/Album folders", n))
	}
	if c.Clashing > 0 && (!msg.auto || len(parts) > 0) {
		parts = append(parts, fmt.Sprintf("%d left in place because the name is taken", c.Clashing))
	}
	text := "✓ Library refreshed · " + strings.Join(parts, " · ")
	switch {
	case msg.undo:
		text = fmt.Sprintf("✓ %d songs are back where they were, and organizing is off", len(c.Moved))
		if c.Left > 0 {
			text += fmt.Sprintf(" · %d files are left, try again when they are not playing", c.Left)
		}
	case len(parts) > 0:
	case msg.auto:
		return nil
	default:
		text += "nothing added or removed"
	}
	m.notify(6*time.Second, text)
	m.appendLog("[library] " + strings.TrimPrefix(text, "✓ "))
	return m.reloadLibraryViews()
}

// followMoves gives queued songs the path their file has now.
func (m *Model) followMoves(moved map[string]provider.Track) {
	if len(moved) == 0 {
		return
	}
	tracks := append([]provider.Track(nil), m.queueTracks...)
	for i, t := range tracks {
		if now, ok := moved[t.ID]; ok {
			now.Container = t.Container
			tracks[i] = now
			if i < len(m.queueIDs) {
				m.queueIDs[i] = views.PlaybackID(now)
			}
		}
	}
	m.queueTracks = tracks
	m.queue.SetTracks(tracks)
}

// reloadLibraryViews makes the library panel and the search show the files as
// they are now.
func (m *Model) reloadLibraryViews() tea.Cmd {
	cmds := []tea.Cmd{m.library.m.Refresh()}
	source := m.searchSource()
	if m.searchQuery != "" && (source == "" || source == localSource) {
		cmds = append(cmds, m.scheduleSearch(m.searchQuery))
	}
	return tea.Batch(cmds...)
}

// organizeCommand handles :organize, which previews, and :organize on, off and undo.
func (m *Model) organizeCommand(arg string) tea.Cmd {
	folder, cfg := m.folder, m.cfg
	if folder == nil {
		m.notify(5*time.Second, ":organize needs a music folder, and does not work in Apple Music mode yet")
		return nil
	}
	if m.folderBusy() {
		return nil
	}
	switch arg {
	case "":
		m.refreshing = true
		m.notify(30*time.Second, "✓ Working out what would move…")
		return func() tea.Msg {
			summary, details, err := folder.Preview(context.Background())
			return folderPreviewMsg{summary: summary, details: details, err: err}
		}
	case "on", "off":
		cfg.SetOrganize(arg == "on")
		if err := cfg.Save(""); err != nil {
			m.notify(6*time.Second, "saving the setting: "+provider.Clean(err.Error()))
			return nil
		}
		if arg == "off" {
			m.notify(5*time.Second, "✓ Organizing is off. :organize undo also puts the files back")
			return nil
		}
		m.notify(30*time.Second, "✓ Organizing the music folder…")
		return m.startRefresh(false)
	case "undo":
		cfg.SetOrganize(false)
		if err := cfg.Save(""); err != nil {
			m.notify(6*time.Second, "saving the setting: "+provider.Clean(err.Error()))
			return nil
		}
		m.refreshing = true
		m.notify(30*time.Second, "✓ Putting the files back…")
		return func() tea.Msg {
			change, err := folder.Undo(context.Background())
			return libraryRefreshedMsg{change: change, err: err, undo: true}
		}
	default:
		m.notify(5*time.Second, "use :organize to preview, then :organize on, off or undo")
		return nil
	}
}

func (m *Model) folderPreviewed(msg folderPreviewMsg) {
	m.refreshing = false
	if msg.err != nil {
		m.notify(6*time.Second, provider.Clean(msg.err.Error()))
		return
	}
	const most = 300 // the log keeps 500 lines
	for i, d := range msg.details {
		if i == most {
			m.appendLog(fmt.Sprintf("[organize] and %d more", len(msg.details)-most))
			break
		}
		m.appendLog("[organize] " + d)
	}
	m.notify(20*time.Second, "✓ "+msg.summary+" · :debug-logs lists them, :organize on starts")
}

// rescanHybrid starts the scan of hybrid mode, which reports back through
// HybridStatusMsg.
func (m *Model) rescanHybrid() {
	started, msg := m.onRescan()
	if started {
		m.hybrid.enabled = true
		m.hybrid.scanning = true
		m.hybrid.err = ""
	} else if strings.Contains(msg, "music_dir is not set") {
		m.hybrid.enabled = true
		m.hybrid.scanning = false
		m.hybrid.err = "no dir"
		m.appendLog("[hybrid] " + msg)
	}
	if msg != "" {
		if started {
			m.errMsg = "✓ " + msg
		} else {
			m.errMsg = msg
		}
		m.errExpiry = time.Now().Add(4 * time.Second)
	}
}

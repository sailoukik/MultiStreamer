package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
	"github.com/sailoukik/MultiStreamer/internal/tui/views"
)

// localSource is the name of the provider for the user's own files.
const localSource = "Local"

// sourceSearcher is a provider that can search its sources one at a time.
type sourceSearcher interface {
	SearchSources() []string
	SearchIn(ctx context.Context, source, query string) (*provider.SearchResult, error)
}

// searchScopes lists what ctrl+s switches between: each source, then "" for all
// of them. It is empty when there is only one source.
func (m *Model) searchScopes() []string {
	s, ok := m.provider.(sourceSearcher)
	if !ok {
		return nil
	}
	names := s.SearchSources()
	if len(names) < 2 {
		return nil
	}
	return append(names, "")
}

// searchSource returns the source being searched, or "" for all of them.
func (m *Model) searchSource() string {
	if scopes := m.searchScopes(); len(scopes) > 0 {
		return scopes[m.searchScope%len(scopes)]
	}
	return ""
}

func (m *Model) nextSearchSource() tea.Cmd {
	scopes := m.searchScopes()
	if len(scopes) == 0 {
		return nil
	}
	m.searchScope = (m.searchScope + 1) % len(scopes)
	return m.scheduleSearch(m.searchQuery)
}

func runSearch(ctx context.Context, prov provider.Provider, source, query string) (*provider.SearchResult, error) {
	if s, ok := prov.(sourceSearcher); ok && source != "" {
		return s.SearchIn(ctx, source, query)
	}
	return prov.Search(ctx, query)
}

func scopeLabel(source string) string {
	switch source {
	case "":
		return "Everywhere"
	case localSource:
		return "My files"
	default:
		return source
	}
}

// searchTabs renders where and what the search looks for, with the key that
// switches each.
func (m *Model) searchTabs(w int) string {
	on := lipgloss.NewStyle().Foreground(styles.ColorAccent).Bold(true)
	off := styles.QueueItemMuted
	tabs := func(labels []string, current int) string {
		out := make([]string, len(labels))
		for i, l := range labels {
			if i == current {
				out[i] = on.Render("[" + l + "]")
			} else {
				out[i] = off.Render(" " + l + " ")
			}
		}
		return strings.Join(out, "")
	}
	kinds := make([]string, 0, views.SearchKindCount)
	for k := range views.SearchKindCount {
		kinds = append(kinds, k.String())
	}
	line := tabs(kinds, int(m.search.Kind()))
	if scopes := m.searchScopes(); len(scopes) > 0 {
		labels := make([]string, len(scopes))
		for i, s := range scopes {
			labels[i] = scopeLabel(s)
		}
		line = tabs(labels, m.searchScope%len(scopes)) + off.Render("│") + line
	}
	return lipgloss.NewStyle().MaxWidth(max(1, w)).Render(line)
}

// libraryRefreshedMsg reports the end of a refresh started by refreshLibrary.
type libraryRefreshedMsg struct {
	change LibraryChange
	err    error
}

func (m *Model) notify(d time.Duration, text string) {
	m.errMsg = text
	m.errExpiry = time.Now().Add(d)
}

// refreshLibrary reads the music folder again, so new files show up without a
// restart.
func (m *Model) refreshLibrary() tea.Cmd {
	if m.onRefresh == nil {
		if m.onRescan == nil {
			m.notify(4*time.Second, "no music folder to refresh (set one with --music-dir)")
			return nil
		}
		m.rescanHybrid()
		return nil
	}
	if m.refreshing {
		m.notify(2*time.Second, "already refreshing the library…")
		return nil
	}
	m.refreshing = true
	m.notify(30*time.Second, "✓ Refreshing the library…")
	refresh := m.onRefresh
	return func() tea.Msg {
		change, err := refresh(context.Background())
		return libraryRefreshedMsg{change: change, err: err}
	}
}

func (m *Model) libraryRefreshed(msg libraryRefreshedMsg) tea.Cmd {
	m.refreshing = false
	if msg.err != nil {
		m.appendLog(fmt.Sprintf("[library] refresh failed: %v", msg.err))
		m.notify(6*time.Second, "refresh failed: "+provider.Clean(msg.err.Error()))
		return nil
	}
	if msg.change.Notice != "" {
		m.appendLog("[library] " + msg.change.Notice)
	}
	text := "✓ Library refreshed · nothing added or removed"
	if c := msg.change; c.Added > 0 || c.Removed > 0 {
		text = fmt.Sprintf("✓ Library refreshed · %d added, %d removed", c.Added, c.Removed)
	}
	m.notify(5*time.Second, text)
	m.appendLog("[library] " + strings.TrimPrefix(text, "✓ "))
	return m.reloadLibraryViews()
}

// reloadLibraryViews makes the library panel and the search show the files as
// they are now.
func (m *Model) reloadLibraryViews() tea.Cmd {
	cmds := []tea.Cmd{m.library.m.Refresh()}
	source := m.searchSource()
	if m.searchQuery != "" && !m.search.InArtist() && (source == "" || source == localSource) {
		cmds = append(cmds, m.scheduleSearch(m.searchQuery))
	}
	return tea.Batch(cmds...)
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

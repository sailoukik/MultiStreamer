package tui

import (
	"context"
	"strings"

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

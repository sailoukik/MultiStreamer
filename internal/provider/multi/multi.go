// Package multi combines several music sources into one provider, so search,
// library and queue can mix local and streamed tracks.
package multi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// Source is one provider and the IDs that belong to it. IDs are never
// rewritten, so every source must use IDs that no other source claims.
type Source struct {
	provider.Provider
	// Owns reports whether an ID (track, album, artist, playlist or station)
	// came from this source. Nil claims every ID, for a source without a prefix
	// of its own; put that one last.
	Owns func(id string) bool
}

// HasPrefix returns an Owns function matching any of the given ID prefixes.
func HasPrefix(prefixes ...string) func(string) bool {
	return func(id string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(id, p) {
				return true
			}
		}
		return false
	}
}

// Provider fans queries out to every source and routes IDs back to their owner.
// It remembers the tracks it returned, so a player can turn IDs into tracks.
type Provider struct {
	sources []Source

	mu   sync.RWMutex
	seen map[string]provider.Track
}

var _ provider.Provider = (*Provider)(nil)

// New combines sources. Results are listed in the order given.
func New(sources ...Source) *Provider {
	return &Provider{sources: sources, seen: make(map[string]provider.Track)}
}

// Track returns a track this provider has returned before.
func (p *Provider) Track(id string) (provider.Track, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	t, ok := p.seen[id]
	return t, ok
}

func (p *Provider) remember(tracks []provider.Track, err error) ([]provider.Track, error) {
	if len(tracks) > 0 {
		p.mu.Lock()
		for _, t := range tracks {
			p.seen[t.ID] = t
		}
		p.mu.Unlock()
	}
	return tracks, err
}

func (p *Provider) owner(id string) (provider.Provider, error) {
	for _, s := range p.sources {
		if s.Owns == nil || s.Owns(id) {
			return s.Provider, nil
		}
	}
	return nil, fmt.Errorf("no music source for %q", provider.Clean(id))
}

// ownerOfAll returns the single source that owns every ID.
func (p *Provider) ownerOfAll(ids []string) (provider.Provider, error) {
	var first provider.Provider
	for _, id := range ids {
		o, err := p.owner(id)
		if err != nil {
			return nil, err
		}
		if first == nil {
			first = o
		} else if o != first {
			return nil, fmt.Errorf("a playlist cannot mix tracks from %s and %s", first.Name(), o.Name())
		}
	}
	if first == nil {
		if len(p.sources) == 0 {
			return nil, errors.New("no music sources")
		}
		first = p.sources[0].Provider
	}
	return first, nil
}

// each queries every source at once. Failures become warnings, and an error
// only when no source succeeded.
func each[T any](p *Provider, fn func(provider.Provider) (T, error)) ([]T, []string, error) {
	results := make([]T, len(p.sources))
	errs := make([]error, len(p.sources))
	var wg sync.WaitGroup
	for i, s := range p.sources {
		wg.Go(func() { results[i], errs[i] = fn(s.Provider) })
	}
	wg.Wait()
	var ok []T
	var warnings []string
	for i, err := range errs {
		if err == nil {
			ok = append(ok, results[i])
			continue
		}
		errs[i] = fmt.Errorf("%s: %w", p.sources[i].Name(), err)
		warnings = append(warnings, errs[i].Error())
	}
	if len(ok) == 0 {
		return nil, warnings, errors.Join(errs...)
	}
	return ok, warnings, nil
}

func flatten[T any](lists [][]T) []T {
	if len(lists) == 1 {
		return lists[0]
	}
	var out []T
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

// Name joins the source names. A single source keeps its own name, which other
// packages use to recognize offline and demo libraries.
func (p *Provider) Name() string {
	return strings.Join(p.SearchSources(), " + ")
}

// IsAuthenticated reports whether any source is ready to use.
func (p *Provider) IsAuthenticated() bool {
	for _, s := range p.sources {
		if s.IsAuthenticated() {
			return true
		}
	}
	return false
}

// SearchSources names the sources SearchIn can search one at a time.
func (p *Provider) SearchSources() []string {
	names := make([]string, len(p.sources))
	for i, s := range p.sources {
		names[i] = s.Name()
	}
	return names
}

// SearchIn searches only the named source.
func (p *Provider) SearchIn(ctx context.Context, source, query string) (*provider.SearchResult, error) {
	for _, s := range p.sources {
		if s.Name() != source {
			continue
		}
		r, err := s.Search(ctx, query)
		if err == nil && r != nil {
			_, _ = p.remember(r.Tracks, nil)
		}
		return r, err
	}
	return nil, fmt.Errorf("no music source named %q", provider.Clean(source))
}

func (p *Provider) Search(ctx context.Context, query string) (*provider.SearchResult, error) {
	results, warnings, err := each(p, func(s provider.Provider) (*provider.SearchResult, error) {
		return s.Search(ctx, query)
	})
	if err != nil {
		return nil, err
	}
	out := &provider.SearchResult{Warnings: warnings}
	for _, r := range results {
		if r == nil {
			continue
		}
		out.Tracks = append(out.Tracks, r.Tracks...)
		out.Albums = append(out.Albums, r.Albums...)
		out.Artists = append(out.Artists, r.Artists...)
		out.Playlists = append(out.Playlists, r.Playlists...)
		out.Warnings = append(out.Warnings, r.Warnings...)
	}
	_, _ = p.remember(out.Tracks, nil)
	return out, nil
}

func (p *Provider) GetLibraryTracks(ctx context.Context) ([]provider.Track, error) {
	lists, _, err := each(p, func(s provider.Provider) ([]provider.Track, error) { return s.GetLibraryTracks(ctx) })
	return p.remember(flatten(lists), err)
}

func (p *Provider) GetLibraryPlaylists(ctx context.Context) ([]provider.Playlist, error) {
	lists, _, err := each(p, func(s provider.Provider) ([]provider.Playlist, error) { return s.GetLibraryPlaylists(ctx) })
	return flatten(lists), err
}

func (p *Provider) GetRecommendations(ctx context.Context) ([]provider.RecommendationGroup, error) {
	groups, _, err := p.GetRecommendationsWithWarnings(ctx)
	return groups, err
}

// GetRecommendationsWithWarnings also names the sources that failed.
func (p *Provider) GetRecommendationsWithWarnings(ctx context.Context) ([]provider.RecommendationGroup, []string, error) {
	var mu sync.Mutex
	var inner []string
	lists, warnings, err := each(p, func(s provider.Provider) ([]provider.RecommendationGroup, error) {
		w, ok := s.(interface {
			GetRecommendationsWithWarnings(context.Context) ([]provider.RecommendationGroup, []string, error)
		})
		if !ok {
			return s.GetRecommendations(ctx)
		}
		groups, ws, err := w.GetRecommendationsWithWarnings(ctx)
		mu.Lock()
		inner = append(inner, ws...)
		mu.Unlock()
		return groups, err
	})
	return flatten(lists), append(warnings, inner...), err
}

// InvalidateLibraryCache clears the caches of the sources that keep one.
func (p *Provider) InvalidateLibraryCache() {
	for _, s := range p.sources {
		if c, ok := s.Provider.(interface{ InvalidateLibraryCache() }); ok {
			c.InvalidateLibraryCache()
		}
	}
}

func (p *Provider) tracksFrom(id string, get func(provider.Provider) ([]provider.Track, error)) ([]provider.Track, error) {
	s, err := p.owner(id)
	if err != nil {
		return nil, err
	}
	return p.remember(get(s))
}

func (p *Provider) GetPlaylistTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.tracksFrom(id, func(s provider.Provider) ([]provider.Track, error) { return s.GetPlaylistTracks(ctx, id) })
}

func (p *Provider) GetAlbumTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.tracksFrom(id, func(s provider.Provider) ([]provider.Track, error) { return s.GetAlbumTracks(ctx, id) })
}

func (p *Provider) GetLibraryAlbumTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.tracksFrom(id, func(s provider.Provider) ([]provider.Track, error) { return s.GetLibraryAlbumTracks(ctx, id) })
}

func (p *Provider) GetCatalogPlaylistTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.tracksFrom(id, func(s provider.Provider) ([]provider.Track, error) { return s.GetCatalogPlaylistTracks(ctx, id) })
}

func (p *Provider) GetStationTracks(ctx context.Context, seed string) ([]provider.Track, error) {
	return p.tracksFrom(seed, func(s provider.Provider) ([]provider.Track, error) { return s.GetStationTracks(ctx, seed) })
}

func (p *Provider) GetArtistAlbums(ctx context.Context, id string) ([]provider.Album, error) {
	s, err := p.owner(id)
	if err != nil {
		return nil, err
	}
	return s.GetArtistAlbums(ctx, id)
}

// CreatePlaylist creates the playlist in the source that owns the tracks.
func (p *Provider) CreatePlaylist(ctx context.Context, name string, trackIDs []string) (provider.Playlist, error) {
	s, err := p.ownerOfAll(trackIDs)
	if err != nil {
		return provider.Playlist{}, err
	}
	return s.CreatePlaylist(ctx, name, trackIDs)
}

func (p *Provider) AddToPlaylist(ctx context.Context, playlistID, trackID string) error {
	s, err := p.ownerOfAll([]string{playlistID, trackID})
	if err != nil {
		return err
	}
	return s.AddToPlaylist(ctx, playlistID, trackID)
}

func (p *Provider) SetSongRating(ctx context.Context, id string, rating provider.Rating) error {
	s, err := p.owner(id)
	if err != nil {
		return err
	}
	return s.SetSongRating(ctx, id, rating)
}

func (p *Provider) GetSongRating(ctx context.Context, id string) (provider.Rating, error) {
	s, err := p.owner(id)
	if err != nil {
		return provider.RatingNone, err
	}
	return s.GetSongRating(ctx, id)
}

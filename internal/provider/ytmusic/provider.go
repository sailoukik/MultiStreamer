package ytmusic

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	// TrackPrefix starts the ID of every track of this provider.
	TrackPrefix    = "ytm:"
	albumPrefix    = "ytm-album:"
	artistPrefix   = "ytm-artist:"
	playlistPrefix = "ytm-playlist:"
)

// Prefixes lists every ID prefix this provider uses.
func Prefixes() []string { return []string{TrackPrefix, albumPrefix, artistPrefix, playlistPrefix} }

// ErrNoAccount is returned for what YouTube Music only offers to accounts.
var ErrNoAccount = errors.New("YouTube Music is used without an account, so it cannot save anything")

// Provider implements provider.Provider for YouTube Music without an account.
type Provider struct{ c *client }

var _ provider.Provider = (*Provider)(nil)

// New returns the provider. It makes no request.
func New() *Provider { return &Provider{c: newClient()} }

func sortedKeys(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }

// Name implements provider.Provider.
func (p *Provider) Name() string { return "YouTube Music" }

// IsAuthenticated implements provider.Provider. No login is needed.
func (p *Provider) IsAuthenticated() bool { return true }

// The search filters of the web player.
const (
	onlySongs     = "EgWKAQIIAWoKEAkQBRAKEAMQBA=="
	onlyAlbums    = "EgWKAQIYAWoKEAkQChAFEAMQBA=="
	onlyArtists   = "EgWKAQIgAWoKEAkQChAFEAMQBA=="
	onlyPlaylists = "EgeKAQQoAEABagoQAxAEEAoQCRAF"
)

// Search implements provider.Provider.
func (p *Provider) Search(ctx context.Context, query string) (*provider.SearchResult, error) {
	filters := []string{onlySongs, onlyAlbums, onlyArtists, onlyPlaylists}
	found := make([][]row, len(filters))
	errs := make([]error, len(filters))
	var wg sync.WaitGroup
	for i, f := range filters {
		wg.Go(func() {
			d, err := p.c.call(ctx, "search", nil, map[string]any{"query": query, "params": f})
			found[i], errs[i] = rows(d), err
		})
	}
	wg.Wait()
	if errs[0] != nil {
		return nil, errs[0]
	}
	out := &provider.SearchResult{Tracks: tracks(found[0])}
	for _, r := range found[1] {
		if strings.HasPrefix(r.page, "MPRE") {
			out.Albums = append(out.Albums, provider.Album{
				ID: albumPrefix + r.page, Title: r.title, Artist: r.artist, ReleaseDate: r.year, ArtworkURL: r.art,
			})
		}
	}
	for _, r := range found[2] {
		if strings.HasPrefix(r.page, "UC") {
			out.Artists = append(out.Artists, provider.Artist{ID: artistPrefix + r.page, Name: r.title})
		}
	}
	for _, r := range found[3] {
		if strings.HasPrefix(r.page, "VL") {
			out.Playlists = append(out.Playlists, provider.Playlist{
				ID: playlistPrefix + r.page, Name: r.title, ArtworkURL: r.art, ReadOnly: true,
			})
		}
	}
	for _, err := range errs[1:] {
		if err != nil {
			out.Warnings = append(out.Warnings, err.Error())
			break
		}
	}
	return out, nil
}

func (p *Provider) browse(ctx context.Context, id, prefix string) (any, error) {
	page, ok := strings.CutPrefix(id, prefix)
	if !ok || !pageID.MatchString(page) {
		return nil, errors.New("not a YouTube Music page")
	}
	return p.c.call(ctx, "browse", nil, map[string]any{"browseId": page})
}

// GetAlbumTracks implements provider.Provider.
func (p *Provider) GetAlbumTracks(ctx context.Context, id string) ([]provider.Track, error) {
	d, err := p.browse(ctx, id, albumPrefix)
	if err != nil {
		return nil, err
	}
	var album row
	if h := find(d, "musicResponsiveHeaderRenderer"); len(h) > 0 {
		album.byline = parseByline(append(append(runs(at(h[0], "straplineTextOne")), run{text: "•"}), runs(at(h[0], "subtitle"))...))
		album.title = text(at(h[0], "title"))
		album.art = artwork(at(h[0], "thumbnail"))
	}
	// The page also lists other albums, but only its own rows can be tracks.
	out := tracks(rows(d))
	for i := range out {
		t := &out[i]
		t.Album, t.ReleaseDate, t.ArtworkURL = album.title, album.year, album.art
		if t.Artist == "" { // rows name the artist only when it differs
			t.Artist = album.artist
		}
	}
	return out, nil
}

// GetLibraryAlbumTracks implements provider.Provider.
func (p *Provider) GetLibraryAlbumTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.GetAlbumTracks(ctx, id)
}

// GetPlaylistTracks implements provider.Provider.
func (p *Provider) GetPlaylistTracks(ctx context.Context, id string) ([]provider.Track, error) {
	d, err := p.browse(ctx, id, playlistPrefix)
	if err != nil {
		return nil, err
	}
	out := tracks(rows(d))
	seen := map[string]bool{}
	for range maxPages {
		next := nextPage(d)
		if next == "" || seen[next] {
			break
		}
		seen[next] = true
		if d, err = p.c.call(ctx, "browse", nil, map[string]any{"continuation": next}); err != nil {
			if len(out) > 0 {
				break // show what there is
			}
			return nil, err
		}
		more := tracks(rows(d))
		if len(more) == 0 {
			break
		}
		out = append(out, more...)
	}
	return out, nil
}

// nextPage returns the token for the rest of a list of tracks. Shelves of
// suggestions have tokens too, but not next to a row.
func nextPage(v any) string {
	switch v := v.(type) {
	case []any:
		if len(v) > 1 && at(v[0], "musicResponsiveListItemRenderer") != nil {
			if c := at(v[len(v)-1], "continuationItemRenderer"); c != nil {
				return firstStr(c, "token")
			}
		}
		for _, x := range v {
			if t := nextPage(x); t != "" {
				return t
			}
		}
	case map[string]any:
		for _, k := range sortedKeys(v) {
			if t := nextPage(v[k]); t != "" {
				return t
			}
		}
	}
	return ""
}

// GetCatalogPlaylistTracks implements provider.Provider.
func (p *Provider) GetCatalogPlaylistTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.GetPlaylistTracks(ctx, id)
}

// card is a cover with two lines of text.
type card struct{ title, page, subtitle, year, art string }

func cards(v any) []card {
	var out []card
	for _, f := range find(v, "musicTwoRowItemRenderer") {
		sub := runs(at(f, "subtitle"))
		out = append(out, card{
			title: text(at(f, "title")), subtitle: text(at(f, "subtitle")), year: parseByline(sub).year,
			page: str(at(f, "navigationEndpoint", "browseEndpoint", "browseId")), art: artwork(f),
		})
	}
	return out
}

// GetArtistAlbums implements provider.Provider.
func (p *Provider) GetArtistAlbums(ctx context.Context, id string) ([]provider.Album, error) {
	d, err := p.browse(ctx, id, artistPrefix)
	if err != nil {
		return nil, err
	}
	name := ""
	for _, h := range find(d, "musicImmersiveHeaderRenderer") {
		name = text(at(h, "title"))
	}
	var out []provider.Album
	for _, shelf := range find(d, "musicCarouselShelfRenderer") {
		title := strings.ToLower(shelfTitle(shelf))
		if !strings.Contains(title, "album") && !strings.Contains(title, "single") {
			continue // such as playlists that feature the artist
		}
		for _, c := range cards(shelf) {
			if strings.HasPrefix(c.page, "MPRE") {
				out = append(out, provider.Album{
					ID: albumPrefix + c.page, Title: c.title, Artist: name, ReleaseDate: c.year, ArtworkURL: c.art,
				})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b provider.Album) int { return strings.Compare(b.ReleaseDate, a.ReleaseDate) })
	return out, nil
}

func shelfTitle(shelf any) string {
	for _, t := range find(at(shelf, "header"), "title") {
		if s := text(t); s != "" {
			return s
		}
	}
	return ""
}

// GetRecommendations implements provider.Provider with the public start page.
func (p *Provider) GetRecommendations(ctx context.Context) ([]provider.RecommendationGroup, error) {
	d, err := p.c.call(ctx, "browse", nil, map[string]any{"browseId": "FEmusic_home"})
	if err != nil {
		return nil, err
	}
	var out []provider.RecommendationGroup
	for _, shelf := range find(d, "musicCarouselShelfRenderer") {
		g := provider.RecommendationGroup{Title: shelfTitle(shelf)}
		for _, c := range cards(shelf) {
			it := provider.RecommendationItem{Title: c.title, Subtitle: c.subtitle}
			switch {
			case strings.HasPrefix(c.page, "MPRE"):
				it.ID, it.Kind = albumPrefix+c.page, "album"
			case strings.HasPrefix(c.page, "VL"):
				it.ID, it.Kind = playlistPrefix+c.page, "playlist"
			default:
				continue
			}
			g.Items = append(g.Items, it)
		}
		if g.Title != "" && len(g.Items) > 0 {
			out = append(out, g)
		}
	}
	return out, nil
}

// GetStationTracks returns the radio YouTube Music builds from a song.
func (p *Provider) GetStationTracks(ctx context.Context, seed string) ([]provider.Track, error) {
	id, ok := strings.CutPrefix(seed, TrackPrefix)
	if !ok || !videoID.MatchString(id) {
		return nil, errors.New("radio needs a song to start from")
	}
	d, err := p.c.call(ctx, "next", url.Values{}, map[string]any{"videoId": id, "playlistId": "RDAMVM" + id, "isAudioOnly": true})
	if err != nil {
		return nil, err
	}
	var out []provider.Track
	for _, f := range find(d, "playlistPanelVideoRenderer") {
		r := row{title: text(at(f, "title")), video: str(at(f, "videoId")), byline: parseByline(runs(at(f, "longBylineText"))),
			art: artwork(at(f, "thumbnail")), clean: !explicit(at(f, "badges"))}
		r.length = parseClock(text(at(f, "lengthText")))
		if t, ok := r.track(); ok && r.video != id {
			out = append(out, t)
		}
	}
	return out, nil
}

// GetLibraryTracks implements provider.Provider. There is no account, so no library.
func (p *Provider) GetLibraryTracks(context.Context) ([]provider.Track, error) { return nil, nil }

// GetLibraryPlaylists implements provider.Provider.
func (p *Provider) GetLibraryPlaylists(context.Context) ([]provider.Playlist, error) { return nil, nil }

// CreatePlaylist implements provider.Provider.
func (p *Provider) CreatePlaylist(context.Context, string, []string) (provider.Playlist, error) {
	return provider.Playlist{}, ErrNoAccount
}

// AddToPlaylist implements provider.Provider.
func (p *Provider) AddToPlaylist(context.Context, string, string) error { return ErrNoAccount }

// SetSongRating implements provider.Provider.
func (p *Provider) SetSongRating(context.Context, string, provider.Rating) error { return ErrNoAccount }

// GetSongRating implements provider.Provider.
func (p *Provider) GetSongRating(context.Context, string) (provider.Rating, error) {
	return provider.RatingNone, nil
}

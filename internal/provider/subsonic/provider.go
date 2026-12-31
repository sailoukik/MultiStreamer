package subsonic

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// ID prefixes. TrackPrefix is also what the player uses to find the stream.
const (
	TrackPrefix    = "subsonic:"
	albumPrefix    = "subsonic-album:"
	artistPrefix   = "subsonic-artist:"
	playlistPrefix = "subsonic-playlist:"

	searchLimit = "40"
	pageSize    = 500
)

// Prefixes lists every ID prefix this source uses.
func Prefixes() []string {
	return []string{TrackPrefix, albumPrefix, artistPrefix, playlistPrefix}
}

// Provider reads a Subsonic server's library.
type Provider struct{ c *client }

var _ provider.Provider = (*Provider)(nil)

// New returns a provider without contacting the server.
func New(creds Credentials) (*Provider, error) {
	c, err := newClient(creds)
	if err != nil {
		return nil, err
	}
	return &Provider{c: c}, nil
}

// Ping checks the address and login.
func (p *Provider) Ping(ctx context.Context) error { return p.c.call(ctx, "ping", nil, nil) }

type song struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Artist       string   `json:"artist"`
	Album        string   `json:"album"`
	Genre        string   `json:"genre"`
	Duration     int      `json:"duration"`
	Track        int      `json:"track"`
	Disc         int      `json:"discNumber"`
	Year         int      `json:"year"`
	Suffix       string   `json:"suffix"`
	BitRate      int      `json:"bitRate"`
	BitDepth     int      `json:"bitDepth"`
	SamplingRate int      `json:"samplingRate"`
	Starred      string   `json:"starred"`
	ISRC         []string `json:"isrc"`
}

type album struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Artist    string `json:"artist"`
	SongCount int    `json:"songCount"`
	Year      int    `json:"year"`
	Song      []song `json:"song"`
}

type artist struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Album []album `json:"album"`
}

type playlist struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SongCount int    `json:"songCount"`
	Entry     []song `json:"entry"`
}

func year(y int) string {
	if y < 1000 || y > 9999 {
		return ""
	}
	return strconv.Itoa(y)
}

func (s song) toTrack() provider.Track {
	t := provider.Track{
		ID:          TrackPrefix + s.ID,
		Title:       provider.Clean(s.Title),
		Artist:      provider.Clean(s.Artist),
		Album:       provider.Clean(s.Album),
		Duration:    time.Duration(max(s.Duration, 0)) * time.Second,
		TrackNumber: max(s.Track, 0),
		DiscNumber:  max(s.Disc, 0),
		ReleaseDate: year(s.Year),
		LocalFormat: strings.ToUpper(provider.Clean(s.Suffix)),
	}
	if s.Genre != "" {
		t.Genres = []string{provider.Clean(s.Genre)}
	}
	if len(s.ISRC) > 0 {
		t.ISRC = provider.NormalizeISRC(s.ISRC[0])
	}
	switch {
	case s.BitDepth > 0 && s.SamplingRate > 0:
		t.BitDepth, t.SampleRate = s.BitDepth, s.SamplingRate
		if t.LocalFormat == "M4A" {
			t.LocalFormat = "ALAC"
		}
	case s.BitRate > 0 && slices.Contains([]string{"MP3", "OGG", "OPUS", "M4A", "AAC"}, t.LocalFormat):
		t.LocalFormat += " " + strconv.Itoa(s.BitRate)
	}
	return t
}

func toTracks(songs []song) []provider.Track {
	out := make([]provider.Track, len(songs))
	for i, s := range songs {
		out[i] = s.toTrack()
	}
	return out
}

func toAlbums(albums []album) []provider.Album {
	out := make([]provider.Album, len(albums))
	for i, a := range albums {
		out[i] = provider.Album{
			ID: albumPrefix + a.ID, Title: provider.Clean(a.Name), Artist: provider.Clean(a.Artist),
			TrackCount: max(a.SongCount, 0), ReleaseDate: year(a.Year),
		}
	}
	return out
}

func toPlaylist(p playlist) provider.Playlist {
	return provider.Playlist{ID: playlistPrefix + p.ID, Name: provider.Clean(p.Name), TrackCount: max(p.SongCount, 0)}
}

func (p *Provider) Name() string          { return "Subsonic" }
func (p *Provider) IsAuthenticated() bool { return true }

type searchResponse struct {
	Result struct {
		Song   []song   `json:"song"`
		Album  []album  `json:"album"`
		Artist []artist `json:"artist"`
	} `json:"searchResult3"`
}

func (p *Provider) Search(ctx context.Context, query string) (*provider.SearchResult, error) {
	var r searchResponse
	err := p.c.call(ctx, "search3", url.Values{"query": {query},
		"songCount": {searchLimit}, "albumCount": {searchLimit}, "artistCount": {searchLimit}}, &r)
	if err != nil {
		return nil, err
	}
	out := &provider.SearchResult{Tracks: toTracks(r.Result.Song), Albums: toAlbums(r.Result.Album)}
	for _, a := range r.Result.Artist {
		out.Artists = append(out.Artists, provider.Artist{ID: artistPrefix + a.ID, Name: provider.Clean(a.Name)})
	}
	return out, nil
}

// GetLibraryTracks lists every song. An empty search returns the whole library
// on Navidrome and other OpenSubsonic servers.
func (p *Provider) GetLibraryTracks(ctx context.Context) ([]provider.Track, error) {
	var out []provider.Track
	for {
		var r searchResponse
		err := p.c.call(ctx, "search3", url.Values{"query": {""}, "albumCount": {"0"}, "artistCount": {"0"},
			"songCount": {strconv.Itoa(pageSize)}, "songOffset": {strconv.Itoa(len(out))}}, &r)
		if err != nil {
			return nil, err
		}
		out = append(out, toTracks(r.Result.Song)...)
		if len(r.Result.Song) < pageSize {
			return out, nil
		}
	}
}

func (p *Provider) GetLibraryPlaylists(ctx context.Context) ([]provider.Playlist, error) {
	var r struct {
		Playlists struct {
			Playlist []playlist `json:"playlist"`
		} `json:"playlists"`
	}
	if err := p.c.call(ctx, "getPlaylists", nil, &r); err != nil {
		return nil, err
	}
	out := make([]provider.Playlist, len(r.Playlists.Playlist))
	for i, pl := range r.Playlists.Playlist {
		out[i] = toPlaylist(pl)
	}
	return out, nil
}

func (p *Provider) GetPlaylistTracks(ctx context.Context, id string) ([]provider.Track, error) {
	var r struct {
		Playlist playlist `json:"playlist"`
	}
	err := p.c.call(ctx, "getPlaylist", url.Values{"id": {strings.TrimPrefix(id, playlistPrefix)}}, &r)
	return toTracks(r.Playlist.Entry), err
}

func (p *Provider) GetCatalogPlaylistTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.GetPlaylistTracks(ctx, id)
}

func (p *Provider) GetAlbumTracks(ctx context.Context, id string) ([]provider.Track, error) {
	var r struct {
		Album album `json:"album"`
	}
	err := p.c.call(ctx, "getAlbum", url.Values{"id": {strings.TrimPrefix(id, albumPrefix)}}, &r)
	return toTracks(r.Album.Song), err
}

func (p *Provider) GetLibraryAlbumTracks(ctx context.Context, id string) ([]provider.Track, error) {
	return p.GetAlbumTracks(ctx, id)
}

func (p *Provider) GetArtistAlbums(ctx context.Context, id string) ([]provider.Album, error) {
	var r struct {
		Artist artist `json:"artist"`
	}
	if err := p.c.call(ctx, "getArtist", url.Values{"id": {strings.TrimPrefix(id, artistPrefix)}}, &r); err != nil {
		return nil, err
	}
	slices.SortStableFunc(r.Artist.Album, func(a, b album) int { return b.Year - a.Year })
	return toAlbums(r.Artist.Album), nil
}

func (p *Provider) CreatePlaylist(ctx context.Context, name string, trackIDs []string) (provider.Playlist, error) {
	v := url.Values{"name": {name}}
	for _, id := range trackIDs {
		v.Add("songId", strings.TrimPrefix(id, TrackPrefix))
	}
	var r struct {
		Playlist playlist `json:"playlist"`
	}
	if err := p.c.call(ctx, "createPlaylist", v, &r); err != nil {
		return provider.Playlist{}, err
	}
	return toPlaylist(r.Playlist), nil
}

func (p *Provider) AddToPlaylist(ctx context.Context, playlistID, trackID string) error {
	return p.c.call(ctx, "updatePlaylist", url.Values{
		"playlistId":  {strings.TrimPrefix(playlistID, playlistPrefix)},
		"songIdToAdd": {strings.TrimPrefix(trackID, TrackPrefix)},
	}, nil)
}

// SetSongRating maps "loved" to a star. The server's own 1 to 5 rating is left
// alone, so there is nowhere to store "suggest less".
func (p *Provider) SetSongRating(ctx context.Context, id string, rating provider.Rating) error {
	method := "unstar"
	switch rating {
	case provider.RatingLoved:
		method = "star"
	case provider.RatingDisliked:
		return errors.New("the Subsonic server has no \"suggest less\" rating")
	}
	return p.c.call(ctx, method, url.Values{"id": {strings.TrimPrefix(id, TrackPrefix)}}, nil)
}

func (p *Provider) GetSongRating(ctx context.Context, id string) (provider.Rating, error) {
	var r struct {
		Song song `json:"song"`
	}
	err := p.c.call(ctx, "getSong", url.Values{"id": {strings.TrimPrefix(id, TrackPrefix)}}, &r)
	if err == nil && r.Song.Starred != "" {
		return provider.RatingLoved, nil
	}
	return provider.RatingNone, err
}

func (p *Provider) GetRecommendations(ctx context.Context) ([]provider.RecommendationGroup, error) {
	var out []provider.RecommendationGroup
	for _, l := range []struct{ kind, title string }{
		{"newest", "Recently added"}, {"recent", "Recently played"}, {"frequent", "Most played"}, {"random", "Random albums"},
	} {
		var r struct {
			List struct {
				Album []album `json:"album"`
			} `json:"albumList2"`
		}
		if err := p.c.call(ctx, "getAlbumList2", url.Values{"type": {l.kind}, "size": {"20"}}, &r); err != nil {
			return nil, err
		}
		g := provider.RecommendationGroup{Title: l.title}
		for _, a := range toAlbums(r.List.Album) {
			g.Items = append(g.Items, provider.RecommendationItem{ID: a.ID, Kind: "album", Title: a.Title, Subtitle: a.Artist})
		}
		if len(g.Items) > 0 {
			out = append(out, g)
		}
	}
	return out, nil
}

// GetStationTracks returns songs the server considers similar to a track.
func (p *Provider) GetStationTracks(ctx context.Context, seed string) ([]provider.Track, error) {
	id, ok := strings.CutPrefix(seed, TrackPrefix)
	if !ok {
		return nil, errors.New("radio needs a track to start from")
	}
	var r struct {
		Similar struct {
			Song []song `json:"song"`
		} `json:"similarSongs"`
	}
	err := p.c.call(ctx, "getSimilarSongs", url.Values{"id": {id}, "count": {"50"}}, &r)
	return toTracks(r.Similar.Song), err
}

package local

import (
	"cmp"
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	albumPrefix  = "local-album:"
	artistPrefix = "local-artist:"
	// ownerSep splits an album ID into its title and what sets it apart from
	// other albums with that title. No cleaned tag contains it.
	ownerSep = "\x1f"
)

// Prefixes lists the prefixes of every ID this package hands out.
func Prefixes() []string { return []string{"local:", albumPrefix, artistPrefix} }

var discFolder = regexp.MustCompile(`(?i)^(cd|disc|disk)[ ._-]*\d+$`)

// albumID identifies the track's album. Two albums can share a title, so the
// album artist belongs to the ID. Without that tag the folder does, because the
// songs of a compilation all name different artists.
func albumID(t provider.Track) string {
	owner := strings.ToLower(t.AlbumArtist)
	if owner == "" {
		dir := filepath.Dir(t.LocalPath)
		if discFolder.MatchString(filepath.Base(dir)) {
			dir = filepath.Dir(dir)
		}
		owner = dir
	}
	return albumPrefix + t.Album + ownerSep + owner
}

// albumsOf groups tracks into albums, in the order the albums first appear.
func albumsOf(tracks []provider.Track) []provider.Album {
	var albums []provider.Album
	index := map[string]int{}
	for _, t := range tracks {
		id := albumID(t)
		i, ok := index[id]
		if !ok {
			i = len(albums)
			index[id] = i
			artist := t.AlbumArtist
			if artist == "" {
				artist = t.Artist
			}
			albums = append(albums, provider.Album{ID: id, Title: t.Album, Artist: artist})
		}
		a := &albums[i]
		a.TrackCount++
		if t.AlbumArtist == "" && !strings.EqualFold(a.Artist, t.Artist) {
			a.Artist = "Various Artists"
		}
	}
	return albums
}

// artistNames returns the artists a track is listed under: the album artist,
// and the track's own unless it only adds guests, as in "Ann feat. Bob".
func artistNames(t provider.Track) []string {
	if t.AlbumArtist == "" {
		return []string{t.Artist}
	}
	if strings.Contains(strings.ToLower(t.Artist), strings.ToLower(t.AlbumArtist)) {
		return []string{t.AlbumArtist}
	}
	return []string{t.AlbumArtist, t.Artist}
}

// matches reports whether text contains every word, in any order.
func matches(words []string, text ...string) bool {
	s := strings.ToLower(strings.Join(text, "\n"))
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

// Search finds songs, albums and artists whose names contain every word of the
// query. Songs found by title come before those found by artist or album.
func (p *Provider) Search(_ context.Context, query string) (*provider.SearchResult, error) {
	out := &provider.SearchResult{}
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return out, nil
	}
	tracks := p.all()
	var others []provider.Track
	seen := map[string]bool{}
	for _, t := range tracks {
		switch {
		case matches(words, t.Title):
			out.Tracks = append(out.Tracks, t)
		case matches(words, t.Title, t.Artist, t.AlbumArtist, t.Album):
			others = append(others, t)
		}
		for _, name := range artistNames(t) {
			if key := strings.ToLower(name); !seen[key] && matches(words, name) {
				seen[key] = true
				out.Artists = append(out.Artists, provider.Artist{ID: artistPrefix + name, Name: name})
			}
		}
	}
	out.Tracks = append(out.Tracks, others...)
	for _, a := range albumsOf(tracks) {
		if matches(words, a.Title, a.Artist) {
			out.Albums = append(out.Albums, a)
		}
	}
	return out, nil
}

// GetAlbumTracks returns an album in disc and track order. An ID that holds only
// a title returns every song with that album title.
func (p *Provider) GetAlbumTracks(_ context.Context, id string) ([]provider.Track, error) {
	title, _, exact := strings.Cut(strings.TrimPrefix(id, albumPrefix), ownerSep)
	var out []provider.Track
	for _, t := range p.all() {
		if t.Album == title && (!exact || albumID(t) == id) {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b provider.Track) int {
		return cmp.Or(cmp.Compare(a.DiscNumber, b.DiscNumber), cmp.Compare(a.TrackNumber, b.TrackNumber))
	})
	return out, nil
}

// GetArtistAlbums returns every album with a song by the artist, by title.
func (p *Provider) GetArtistAlbums(_ context.Context, id string) ([]provider.Album, error) {
	name := strings.TrimPrefix(id, artistPrefix)
	tracks := p.all()
	wanted := map[string]bool{}
	for _, t := range tracks {
		if slices.ContainsFunc(artistNames(t), func(n string) bool { return strings.EqualFold(n, name) }) {
			wanted[albumID(t)] = true
		}
	}
	albums := slices.DeleteFunc(albumsOf(tracks), func(a provider.Album) bool { return !wanted[a.ID] })
	slices.SortStableFunc(albums, func(a, b provider.Album) int {
		return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	return albums, nil
}

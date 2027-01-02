package cmd

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/discovery"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
	"github.com/sailoukik/MultiStreamer/internal/provider/multi"
)

// libraryWait is how long startup waits for the first scan of the music folder.
const libraryWait = 10 * time.Second

// appleSource is what hybrid mode needs from the Apple Music provider.
type appleSource interface {
	provider.Provider
	discovery.SimilarArtistsProvider
}

// hybridLibrary shows the user's own files and Apple Music as one library. It
// passes on Apple's similar-artist lookups, which Discovery relies on.
type hybridLibrary struct {
	*multi.Provider
	apple appleSource
}

func newHybridLibrary(files *localProvider.Provider, apple appleSource) *hybridLibrary {
	return &hybridLibrary{
		Provider: multi.New(
			multi.Source{Provider: files, Owns: multi.HasPrefix(localProvider.Prefixes()...)},
			multi.Source{Provider: apple}, // Apple IDs have no common prefix
		),
		apple: apple,
	}
}

func (h *hybridLibrary) GetSongArtistID(ctx context.Context, songID string) (string, error) {
	if strings.HasPrefix(songID, "local:") {
		return "", errors.New("not an Apple Music song")
	}
	return h.apple.GetSongArtistID(ctx, songID)
}

func (h *hybridLibrary) GetSimilarArtists(ctx context.Context, artistID string, limit int) ([]provider.Artist, error) {
	return h.apple.GetSimilarArtists(ctx, artistID, limit)
}

func (h *hybridLibrary) GetArtistTopSongs(ctx context.Context, artistID string, limit int) ([]provider.Track, error) {
	return h.apple.GetArtistTopSongs(ctx, artistID, limit)
}

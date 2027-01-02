package cmd

import (
	"context"

	"github.com/sailoukik/MultiStreamer/internal/provider"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
	"github.com/sailoukik/MultiStreamer/internal/tui"
)

// refreshFiles returns the function behind the refresh key: it reads the music
// folder again and tells the player which files exist now.
func refreshFiles(files *localProvider.Provider, plyr interface{ UpdateLibrary([]provider.Track) }) func(context.Context) (tui.LibraryChange, error) {
	return func(ctx context.Context) (tui.LibraryChange, error) {
		var change tui.LibraryChange
		before, err := files.GetLibraryTracks(ctx)
		if err != nil {
			return change, err
		}
		if err := files.Rescan(ctx); err != nil {
			return change, err
		}
		after, err := files.GetLibraryTracks(ctx)
		if err != nil {
			return change, err
		}
		plyr.UpdateLibrary(after)
		old := make(map[string]bool, len(before))
		for _, t := range before {
			old[t.ID] = true
		}
		for _, t := range after {
			if old[t.ID] {
				delete(old, t.ID)
			} else {
				change.Added++
			}
		}
		change.Removed = len(old)
		change.Notice = files.ScanNotice()
		return change, nil
	}
}

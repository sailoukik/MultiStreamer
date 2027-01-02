package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/player"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
	"github.com/sailoukik/MultiStreamer/internal/tui"
)

// libraryPlayer is the player of the user's own files.
type libraryPlayer interface {
	GetState() (*player.State, error)
	// UpdateLibrary takes the files that exist now, and the ones that moved by
	// their old ID.
	UpdateLibrary(tracks []provider.Track, moved map[string]provider.Track)
}

// musicFolder refreshes the music folder and keeps it organized.
type musicFolder struct {
	files *localProvider.Provider
	org   *localProvider.Organizer
	plyr  libraryPlayer
	cfg   *config.Config

	mu      sync.Mutex // one change to the folder at a time
	last    string     // signature after the last refresh
	copying bool       // some songs were only just written then
	blocked []string   // songs in use then, if that kept one from moving
}

func newMusicFolder(files *localProvider.Provider, plyr libraryPlayer, cfg *config.Config) *musicFolder {
	log := filepath.Join(filepath.Dir(cfg.SessionsDir()), "organized-files.json")
	return &musicFolder{files: files, plyr: plyr, cfg: cfg, org: localProvider.NewOrganizer(files, log)}
}

// inUse lists the songs whose files must not move now: the one that is playing,
// and any the engine has already opened to continue with.
func (f *musicFolder) inUse() []string {
	var ids []string
	if s, err := f.plyr.GetState(); err == nil && s != nil && s.Track != nil {
		ids = append(ids, s.Track.ID)
	}
	if s, ok := f.plyr.(interface{ StagedIDs() []string }); ok {
		ids = append(ids, s.StagedIDs()...)
	}
	return ids
}

// Refresh reads the folder again and, if the user turned that on, organizes it.
func (f *musicFolder) Refresh(ctx context.Context) (tui.LibraryChange, error) {
	return f.change(ctx, func(c *tui.LibraryChange) (map[string]provider.Track, error) {
		f.copying, f.blocked = false, nil
		if !f.cfg.GetOrganize() {
			return nil, f.files.Rescan(ctx)
		}
		inUse := f.inUse()
		plan, moved, err := f.org.Organize(ctx, inUse)
		f.copying = plan.Copying > 0
		if plan.InUse > 0 {
			f.blocked = inUse
		}
		c.Clashing = plan.Clashing
		return moved, err
	})
}

// Undo puts the files back where they were before they were organized.
func (f *musicFolder) Undo(ctx context.Context) (tui.LibraryChange, error) {
	return f.change(ctx, func(c *tui.LibraryChange) (map[string]provider.Track, error) {
		moved, left, err := f.org.Undo(ctx, f.inUse())
		c.Left = left
		return moved, err
	})
}

func (f *musicFolder) change(ctx context.Context, do func(*tui.LibraryChange) (map[string]provider.Track, error)) (tui.LibraryChange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var change tui.LibraryChange
	before, err := f.files.GetLibraryTracks(ctx)
	if err != nil {
		return change, err
	}
	// After an error some files may have moved all the same.
	moved, doErr := do(&change)
	after, err := f.files.GetLibraryTracks(ctx)
	if err != nil {
		return change, err
	}
	f.plyr.UpdateLibrary(after, moved)
	old := make(map[string]bool, len(before))
	for _, t := range before {
		id := t.ID
		if now, ok := moved[id]; ok {
			id = now.ID
		}
		old[id] = true
	}
	for _, t := range after {
		if old[t.ID] {
			delete(old, t.ID)
		} else {
			change.Added++
		}
	}
	change.Removed = len(old)
	change.Moved = moved
	change.Notice = f.files.ScanNotice()
	f.last, _ = f.org.Signature(ctx)
	return change, doErr
}

// Changed reports whether a refresh would find something new to organize.
func (f *musicFolder) Changed(ctx context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	sig, err := f.org.Signature(ctx)
	if err != nil {
		return false
	}
	// A song that was playing can move once something else plays.
	return sig != f.last || f.copying || (f.blocked != nil && !slices.Equal(f.inUse(), f.blocked))
}

// Preview describes what organizing would do, without touching a file.
func (f *musicFolder) Preview(ctx context.Context) (summary string, details []string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.files.Rescan(ctx); err != nil {
		return "", nil, err
	}
	plan, err := f.org.Plan(nil)
	if err != nil {
		return "", nil, err
	}
	for _, m := range plan.Moves {
		details = append(details, m.From+" → "+m.To)
	}
	summary = fmt.Sprintf("%d songs would move into Artist/Album folders", plan.Songs)
	if plan.Untagged > 0 {
		summary += fmt.Sprintf(", %d without an artist tag stay", plan.Untagged)
	}
	if plan.Clashing > 0 {
		summary += fmt.Sprintf(", %d stay because the name is taken", plan.Clashing)
	}
	return summary, details, nil
}

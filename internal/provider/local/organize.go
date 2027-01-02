package local

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// Organizer sorts the files of a music folder into Artist/Album folders. Files
// keep their names, nothing is ever overwritten or deleted, and every move is
// written down first so that Undo can put the files back.
type Organizer struct {
	files *Provider
	log   string        // the file that lists the moves
	quiet time.Duration // how long a file must be unchanged, in case it is still being copied
}

// Move is one file's old and new path, relative to the music folder.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Plan is what Organize would do.
type Plan struct {
	Moves []Move // songs, and the lyrics and covers that go with them
	Songs int    // how many of the moves are songs
	// InUse songs are playing, and Copying ones have only just been written.
	// Clashing ones have the name of a file that is already in their album
	// folder. Untagged ones do not name an artist. All stay where they are.
	InUse, Copying, Clashing, Untagged int
}

// NewOrganizer returns an Organizer that records its moves in logPath.
func NewOrganizer(files *Provider, logPath string) *Organizer {
	return &Organizer{files: files, log: logPath, quiet: 5 * time.Second}
}

// errBroadFolder refuses folders that hold more than music.
var errBroadFolder = errors.New("the music folder is your home folder or contains it; choose a folder that holds only music")

func (o *Organizer) root() (string, error) {
	root := canonicalMusicDir(o.files.dir)
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(root, canonicalMusicDir(home)); err == nil && filepath.IsLocal(rel) {
			return "", errBroadFolder
		}
	}
	return root, nil
}

var (
	guestCredit = regexp.MustCompile(`(?i)\s*[(\[]?\b(feat\.?|ft\.?|featuring)\s.*$`)
	unsafeChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f\x7f]+`)
	deviceName  = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
)

const maxFolderName = 120 // bytes; most file systems allow 255

// folderName turns a tag into a name that works on Linux, Windows and macOS.
func folderName(s string) string {
	s = strings.Trim(unsafeChars.ReplaceAllString(s, "_"), " ")
	for len(s) > maxFolderName {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	s = strings.TrimRight(s, " .")
	if strings.HasPrefix(s, ".") || deviceName.MatchString(s) {
		s = "_" + s
	}
	return s
}

const variousArtists = "Various Artists"

// mainArtist drops guests: "Ann feat. Bob" and "Ann; Bob" are both Ann.
func mainArtist(s string) string {
	first, _, _ := strings.Cut(s, ";")
	return cmp.Or(strings.TrimSpace(guestCredit.ReplaceAllString(first, "")), s)
}

// folderArtist is the artist whose folder an album belongs in. Songs of a
// compilation go to their own artist when that is the same for all of them.
func folderArtist(tracks []provider.Track) string {
	artist := ""
	for _, t := range tracks {
		a := mainArtist(t.Artist)
		if t.AlbumArtist != "" && !strings.EqualFold(t.AlbumArtist, variousArtists) {
			a = mainArtist(t.AlbumArtist)
		}
		if artist == "" {
			artist = a
		} else if !strings.EqualFold(a, artist) {
			return variousArtists
		}
	}
	return artist
}

// spelling settles on one spelling per folder, so that "ABBA" and "Abba" do not
// become two. A folder that exists wins.
type spelling struct {
	root string
	seen map[string]map[string]string // parent folder, then lower-case name
}

func (s *spelling) of(parent, name string) string {
	names, ok := s.seen[parent]
	if !ok {
		names = map[string]string{}
		entries, _ := os.ReadDir(filepath.Join(s.root, parent))
		for _, e := range entries {
			if e.IsDir() {
				names[strings.ToLower(e.Name())] = e.Name()
			}
		}
		s.seen[parent] = names
	}
	key := strings.ToLower(name)
	if _, ok := names[key]; !ok {
		names[key] = name
	}
	return names[key]
}

var coverFile = regexp.MustCompile(`(?i)^(cover|folder|front|album|albumart)\.(jpe?g|png|webp)$`)

func hidden(rel string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(p string) bool { return strings.HasPrefix(p, ".") })
}

// Plan works out the moves from the last scan. Songs in use, given by ID, wait.
func (o *Organizer) Plan(inUse []string) (Plan, error) {
	root, err := o.root()
	if err != nil {
		return Plan{}, err
	}
	var plan Plan
	type folder struct {
		names   []fs.DirEntry
		cue     bool
		targets map[string]bool // where its songs go; "" for one that stays
	}
	folders := map[string]*folder{}
	albums := map[string][]provider.Track{}
	var order []string
	rels := map[string]string{} // by track ID
	for _, t := range o.files.all() {
		rel, err := filepath.Rel(root, t.LocalPath)
		if err != nil || !filepath.IsLocal(rel) || hidden(rel) {
			continue
		}
		rels[t.ID] = rel
		dir := filepath.Dir(rel)
		if folders[dir] == nil {
			f := &folder{targets: map[string]bool{}}
			f.names, _ = os.ReadDir(filepath.Join(root, dir))
			f.cue = slices.ContainsFunc(f.names, func(e fs.DirEntry) bool { return strings.EqualFold(filepath.Ext(e.Name()), ".cue") })
			folders[dir] = f
		}
		id := albumID(t)
		if t.Album == unknownAlbum {
			id = t.ID // such songs have nothing in common
		}
		if albums[id] == nil {
			order = append(order, id)
		}
		albums[id] = append(albums[id], t)
	}

	taken := map[string]bool{}
	claim := func(to string) bool {
		key := strings.ToLower(to)
		if taken[key] {
			return false
		}
		if _, err := os.Lstat(filepath.Join(root, to)); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		taken[key] = true
		return true
	}
	names := &spelling{root: root, seen: map[string]map[string]string{}}
	for _, id := range order {
		tracks := albums[id]
		artist := folderArtist(tracks)
		discs := map[int]bool{}
		for _, t := range tracks {
			discs[max(1, t.DiscNumber)] = true
		}
		for _, t := range tracks {
			rel := rels[t.ID]
			dir, name := filepath.Split(rel)
			dir = filepath.Clean(dir)
			f := folders[dir]
			f.targets[""] = true // until it is clear that the song moves
			if artist == unknownArtist || folderName(artist) == "" {
				plan.Untagged++
				continue
			}
			if f.cue {
				continue // a cue sheet names its files, so keep them together
			}
			target := names.of(".", folderName(artist))
			if album := folderName(t.Album); album != "" && t.Album != unknownAlbum {
				target = filepath.Join(target, names.of(target, album))
				switch {
				case discFolder.MatchString(filepath.Base(dir)):
					target = filepath.Join(target, names.of(target, filepath.Base(dir)))
				case len(discs) > 1:
					target = filepath.Join(target, names.of(target, fmt.Sprintf("CD %d", max(1, t.DiscNumber))))
				}
			}
			if target == dir {
				continue
			}
			info, err := os.Lstat(filepath.Join(root, rel))
			if err != nil {
				continue
			}
			if slices.Contains(inUse, t.ID) {
				plan.InUse++
				continue
			}
			if time.Since(info.ModTime()).Abs() < o.quiet {
				plan.Copying++
				continue
			}
			if !claim(filepath.Join(target, name)) {
				plan.Clashing++
				continue
			}
			delete(f.targets, "")
			f.targets[target] = true
			plan.Songs++
			plan.Moves = append(plan.Moves, Move{From: rel, To: filepath.Join(target, name)})
			lyrics := strings.TrimSuffix(name, filepath.Ext(name)) + ".lrc"
			for _, e := range f.names {
				if e.Type().IsRegular() && strings.EqualFold(e.Name(), lyrics) && claim(filepath.Join(target, e.Name())) {
					plan.Moves = append(plan.Moves, Move{From: filepath.Join(dir, e.Name()), To: filepath.Join(target, e.Name())})
				}
			}
		}
	}
	// A cover follows the songs when its whole folder goes to one album.
	dirs := make([]string, 0, len(folders))
	for dir := range folders {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, dir := range dirs {
		f := folders[dir]
		if len(f.targets) != 1 || f.targets[""] {
			continue
		}
		for target := range f.targets {
			for _, e := range f.names {
				if e.Type().IsRegular() && coverFile.MatchString(e.Name()) && claim(filepath.Join(target, e.Name())) {
					plan.Moves = append(plan.Moves, Move{From: filepath.Join(dir, e.Name()), To: filepath.Join(target, e.Name())})
				}
			}
		}
	}
	return plan, nil
}

// Organize reads the folder, carries out the plan and reads the folder again.
// It returns the plan and the songs that moved, as they are now, by old ID.
func (o *Organizer) Organize(ctx context.Context, inUse []string) (Plan, map[string]provider.Track, error) {
	if err := o.files.Rescan(ctx); err != nil {
		return Plan{}, nil, err
	}
	plan, err := o.Plan(inUse)
	if err != nil || len(plan.Moves) == 0 {
		return plan, nil, err
	}
	log, err := o.readLog()
	if err != nil {
		return plan, nil, err
	}
	dir, err := o.root()
	if err != nil {
		return plan, nil, err
	}
	log[dir] = append(log[dir], plan.Moves...)
	if err := o.writeLog(log); err != nil {
		return plan, nil, fmt.Errorf("nothing was moved, because the undo list could not be saved: %w", err)
	}
	moved, err := o.carryOut(ctx, dir, plan.Moves)
	return plan, moved, err
}

// Undo puts every file Organize has moved back where it was. It returns the
// songs that moved by old ID, and how many files could not be put back.
func (o *Organizer) Undo(ctx context.Context, inUse []string) (moved map[string]provider.Track, left int, err error) {
	dir, err := o.root()
	if err != nil {
		return nil, 0, err
	}
	log, err := o.readLog()
	if err != nil {
		return nil, 0, err
	}
	var moves, kept []Move
	for _, m := range slices.Backward(log[dir]) {
		// A file that waits keeps its earlier moves too.
		if slices.Contains(inUse, "local:"+filepath.Join(dir, m.To)) ||
			slices.ContainsFunc(kept, func(k Move) bool { return k.From == m.To }) {
			kept = append(kept, m)
			continue
		}
		moves = append(moves, Move{From: m.To, To: m.From})
	}
	moved, err = o.carryOut(ctx, dir, moves)
	// What is still at its new place, and not at its old one, stays listed.
	for _, m := range moves {
		_, atNew := os.Lstat(filepath.Join(dir, m.From))
		_, atOld := os.Lstat(filepath.Join(dir, m.To))
		if atNew == nil && atOld != nil {
			kept = append(kept, Move{From: m.To, To: m.From})
		}
	}
	slices.Reverse(kept)
	log[dir] = kept
	if len(kept) == 0 {
		delete(log, dir)
	}
	return moved, len(kept), errors.Join(err, o.writeLog(log))
}

// carryOut moves the files that can be moved, removes the folders that left
// empty, and reads the music folder again.
func (o *Organizer) carryOut(ctx context.Context, dir string, moves []Move) (map[string]provider.Track, error) {
	root, err := os.OpenRoot(dir) // keeps every move inside the music folder
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	before := map[string]string{} // the path each moved file had at first, by its path now
	var failures []error
	for _, m := range moves {
		if ctx.Err() != nil {
			break
		}
		if err := moveFile(root, m); err != nil {
			if !errors.Is(err, errSkipped) {
				failures = append(failures, err)
			}
			continue
		}
		first, again := before[m.From] // undoing can move a file twice
		if !again {
			first = m.From
		}
		delete(before, m.From)
		before[m.To] = first
		for d := filepath.Dir(m.From); d != "." && root.Remove(d) == nil; d = filepath.Dir(d) { //nolint:revive // Remove fails on a folder that is not empty
		}
	}
	moveCached(dir, before)
	scanErr := o.files.Rescan(context.WithoutCancel(ctx))
	moved := map[string]provider.Track{}
	for to, from := range before {
		if t, ok := o.files.Track("local:" + filepath.Join(dir, to)); ok {
			moved["local:"+filepath.Join(dir, from)] = t
		}
	}
	if n := len(failures); n > 0 {
		return moved, errors.Join(fmt.Errorf("%s could not be moved: %w", fileCount(n), failures[0]), scanErr)
	}
	return moved, errors.Join(ctx.Err(), scanErr)
}

var errSkipped = errors.New("nothing to move, or the name is taken")

func moveFile(root *os.Root, m Move) error {
	info, err := root.Lstat(m.From)
	if err != nil || !info.Mode().IsRegular() {
		return errSkipped
	}
	if _, err := root.Lstat(m.To); err == nil {
		return errSkipped
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := root.MkdirAll(filepath.Dir(m.To), 0o755); err != nil {
		return err
	}
	return root.Rename(m.From, m.To)
}

// Signature changes when a song is added to, changed in or removed from the folder.
func (o *Organizer) Signature(ctx context.Context) (string, error) {
	n, size, newest := 0, int64(0), int64(0)
	err := filepath.WalkDir(canonicalMusicDir(o.files.dir), func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !d.Type().IsRegular() || !supportedExts[strings.ToLower(filepath.Ext(path))] {
			return nil //nolint:nilerr // an unreadable folder is not a change
		}
		if info, err := d.Info(); err == nil {
			n++
			size += info.Size()
			newest = max(newest, info.ModTime().UnixNano())
		}
		return nil
	})
	return fmt.Sprint(n, size, newest), err
}

func (o *Organizer) readLog() (map[string][]Move, error) {
	log := map[string][]Move{}
	b, err := os.ReadFile(o.log)
	if errors.Is(err, fs.ErrNotExist) {
		return log, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &log)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the undo list: %w", err)
	}
	return log, nil
}

func (o *Organizer) writeLog(log map[string][]Move) error {
	b, err := json.MarshalIndent(log, "", " ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(o.log)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".organized-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(b)
	if err := cmp.Or(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), o.log)
}

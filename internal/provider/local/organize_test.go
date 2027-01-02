package local

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// flacWith returns a one-second 24/96 FLAC header with tags and size bytes of audio.
func flacWith(size int, tags ...string) []byte {
	var b, vc bytes.Buffer
	b.WriteString("fLaC\x00\x00\x00\x22")
	var si [34]byte
	binary.BigEndian.PutUint64(si[10:], 96000<<44|1<<41|23<<36|96000)
	b.Write(si[:])
	le := func(n int) { _ = binary.Write(&vc, binary.LittleEndian, uint32(n)) } //nolint:gosec // small
	le(0)
	le(len(tags))
	for _, t := range tags {
		le(len(t))
		vc.WriteString(t)
	}
	b.Write([]byte{0x84, 0, byte(vc.Len() >> 8), byte(vc.Len())}) //nolint:gosec // small
	b.Write(vc.Bytes())
	b.Write(make([]byte, size))
	return b.Bytes()
}

type organizeFixture struct {
	dir string
	p   *Provider
	o   *Organizer
}

func newOrganizeFixture(t *testing.T) *organizeFixture {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := canonicalMusicDir(t.TempDir())
	p := Unscanned(dir)
	return &organizeFixture{dir: dir, p: p, o: NewOrganizer(p, filepath.Join(t.TempDir(), "log.json"))}
}

// put writes an old enough file. Tags are artist, album, album artist and disc.
func (f *organizeFixture) put(t *testing.T, rel string, tags ...string) {
	t.Helper()
	path := filepath.Join(f.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	data := []byte(rel)
	if strings.HasSuffix(rel, ".flac") {
		list := []string{"TITLE=" + rel}
		for i, k := range []string{"ARTIST=", "ALBUM=", "ALBUMARTIST=", "DISCNUMBER="} {
			if i < len(tags) && tags[i] != "" {
				list = append(list, k+tags[i])
			}
		}
		data = flacWith(0, list...)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

// tree maps every file to its content, and lists the empty folders.
func (f *organizeFixture) tree(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(f.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(f.dir, path)
		if d.IsDir() {
			if entries, _ := os.ReadDir(path); len(entries) == 0 {
				out[filepath.ToSlash(rel)+"/"] = ""
			}
			return nil
		}
		b, err := os.ReadFile(path) //nolint:gosec // a file in the test folder
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *organizeFixture) organize(t *testing.T, inUse ...string) Plan {
	t.Helper()
	plan, _, err := f.o.Organize(t.Context(), inUse)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestOrganizeAndUndo(t *testing.T) {
	f := newOrganizeFixture(t)
	f.put(t, "dump/one.flac", "Ann feat. Bob", "Hits")
	f.put(t, "dump/one.lrc")
	f.put(t, "dump/two.flac", "Ann", "Hits")
	f.put(t, "dump/semicolon.flac", "Cat; Kitty", "Purr", "Cat; Kitty")
	f.put(t, "dump/notes.txt")
	f.put(t, "set/a.flac", "Dee", "Mix", "Various Artists")
	f.put(t, "set/b.flac", "Eve", "Mix", "Various Artists")
	f.put(t, "set/cover.jpg")
	f.put(t, "lone.flac", "Fay", "Karaoke", "Various Artists")
	f.put(t, "odd.flac", "Ann", "Hits", "..") // no usable folder name
	f.put(t, "single.flac", "Gus")
	f.put(t, "untagged.flac")
	f.put(t, "d1.flac", "Hal", "Double", "Hal", "1")
	f.put(t, "d2.flac", "Hal", "Double", "Hal", "2")
	f.put(t, "rip/album.flac", "Ivy", "Rip")
	f.put(t, "rip/album.cue")
	f.put(t, ".hidden/h.flac", "Jay", "Hid")
	f.put(t, "ABBA/Gold/x.flac", "ABBA", "Gold")
	f.put(t, "y.flac", "Abba", "GOLD", "abba")
	before := f.tree(t)

	plan := f.organize(t)
	after := f.tree(t)
	want := []string{
		"Ann/Hits/one.flac", "Ann/Hits/one.lrc", "Ann/Hits/two.flac", "Cat/Purr/semicolon.flac", "dump/notes.txt",
		"Various Artists/Mix/a.flac", "Various Artists/Mix/b.flac", "Various Artists/Mix/cover.jpg",
		"Fay/Karaoke/lone.flac", "Gus/single.flac", "untagged.flac",
		"Hal/Double/CD 1/d1.flac", "Hal/Double/CD 2/d2.flac", "rip/album.flac", "rip/album.cue", ".hidden/h.flac",
		"ABBA/Gold/x.flac", "ABBA/Gold/y.flac",
	}
	for _, name := range want {
		if _, ok := after[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
	if plan.Untagged != 2 || len(after) != len(before) {
		t.Errorf("%d untagged; %d files became %d:\n%s", plan.Untagged, len(before), len(after),
			strings.Join(slices.Sorted(maps.Keys(after)), "\n"))
	}
	if again := f.organize(t); len(again.Moves) != 0 {
		t.Errorf("an organized folder must stay as it is, got %v", again.Moves)
	}

	// Files added later are part of the same undo.
	f.put(t, "late.flac", "Ann", "Later")
	before["late.flac"] = string(flacWith(0, "TITLE=late.flac", "ARTIST=Ann", "ALBUM=Later"))
	f.organize(t)
	if _, left, err := f.o.Undo(t.Context(), nil); err != nil || left != 0 {
		t.Fatalf("undo: %d left, %v", left, err)
	}
	if got := f.tree(t); !maps.Equal(got, before) {
		t.Errorf("undo did not restore the folder:\n%s", strings.Join(slices.Sorted(maps.Keys(got)), "\n"))
	}
}

func TestOrganizeNeverOverwrites(t *testing.T) {
	f := newOrganizeFixture(t)
	f.put(t, "Ann/Hits/a.flac", "Ann", "Hits", "Ann")
	f.put(t, "x/a.flac", "Ann", "Hits", "Ann", "") // another file of the same name
	f.put(t, "y/b.flac", "Ann", "Hits", "Ann")
	f.put(t, "z/B.flac", "Ann", "Hits", "Ann") // the same file name on Windows and macOS
	before := f.tree(t)
	plan := f.organize(t)
	after := f.tree(t)
	if plan.Clashing != 2 || plan.Songs != 1 {
		t.Errorf("plan: %+v", plan)
	}
	if after["Ann/Hits/a.flac"] != before["Ann/Hits/a.flac"] || after["x/a.flac"] != before["x/a.flac"] || len(after) != 4 {
		t.Errorf("a file was lost or changed: %v", slices.Collect(maps.Keys(after)))
	}
}

func TestOrganizeLeavesFilesInUse(t *testing.T) {
	f := newOrganizeFixture(t)
	f.put(t, "playing.flac", "Ann", "Hits")
	f.put(t, "copying.flac", "Ann", "Hits")
	now := time.Now()
	if err := os.Chtimes(filepath.Join(f.dir, "copying.flac"), now, now); err != nil {
		t.Fatal(err)
	}
	playing := "local:" + filepath.Join(f.dir, "playing.flac")
	if plan := f.organize(t, playing); plan.InUse != 1 || plan.Copying != 1 || len(plan.Moves) != 0 {
		t.Fatalf("plan: %+v", plan)
	}
	f.o.quiet = 0
	_, moved, err := f.o.Organize(t.Context(), nil)
	if err != nil || moved[playing].LocalPath != filepath.Join(f.dir, "Ann", "Hits", "playing.flac") {
		t.Fatalf("moved = %v, %v", moved, err)
	}
	// Undo leaves a song that plays, and puts it back the next time.
	inUse := []string{moved[playing].ID}
	if _, left, err := f.o.Undo(t.Context(), inUse); err != nil || left != 1 {
		t.Fatalf("undo: %d left, %v", left, err)
	}
	if _, left, err := f.o.Undo(t.Context(), nil); err != nil || left != 0 {
		t.Fatalf("second undo: %d left, %v", left, err)
	}
	if got := f.tree(t); len(got) != 2 || got["playing.flac"] == "" {
		t.Fatalf("got %v", slices.Collect(maps.Keys(got)))
	}
}

func TestOrganizeStaysInsideTheFolder(t *testing.T) {
	f := newOrganizeFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.dir, "Ann")); err != nil {
		t.Skip(err)
	}
	f.put(t, "a.flac", "Ann", "Hits")
	if _, _, err := f.o.Organize(t.Context(), nil); err == nil {
		t.Error("want an error for a folder that leads out of the music folder")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Error("a file left the music folder")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "a.flac")); err != nil {
		t.Error(err)
	}

	t.Setenv("HOME", f.dir)
	t.Setenv("USERPROFILE", f.dir)
	if _, err := f.o.Plan(nil); !errors.Is(err, errBroadFolder) {
		t.Errorf("the home folder was accepted: %v", err)
	}
}

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{
		"AC/DC": "AC_DC", "..": "", ".hack": "_.hack", "What?": "What_", "Etc. ": "Etc", "CON": "_CON", "nul.x": "_nul.x",
		"Con Funk Shun": "Con Funk Shun", "Sigur Rós": "Sigur Rós", "a\x00b": "a_b",
	} {
		if got := folderName(in); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := folderName(strings.Repeat("é", 200)); len(got) > maxFolderName || !strings.HasSuffix(got, "é") {
		t.Errorf("long name: %d bytes", len(got))
	}
}

func TestBitrateLeavesOutTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.flac")
	data := flacWith(300000, "ARTIST="+strings.Repeat("x", 50000)) // one second
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := trackFromFile(path)
	if err != nil || tr.Bitrate != 2400 || !tr.HiRes() {
		t.Fatalf("bit rate %d, hi-res %v, %v; want 2400 and hi-res", tr.Bitrate, tr.HiRes(), err)
	}
	if got := tr.LocalQuality(); got != "FLAC 24/96 · 2400 kbps" {
		t.Errorf("quality %q", got)
	}
}

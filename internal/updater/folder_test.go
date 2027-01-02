package updater

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func releaseZip(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "r.zip")
	f, err := os.Create(path) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(zw.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}

func oldInstall(t *testing.T) (dir, exe string) {
	t.Helper()
	dir = t.TempDir()
	exe = filepath.Join(dir, "multistreamer.exe")
	if err := errors.Join(os.Mkdir(filepath.Join(dir, pluginDir), 0o750),
		os.WriteFile(exe, []byte("old exe"), 0o600),
		os.WriteFile(filepath.Join(dir, "a.dll"), []byte("old a"), 0o600),
		os.WriteFile(filepath.Join(dir, pluginDir, "p.dll"), []byte("old p"), 0o600),
		os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("mine"), 0o600)); err != nil {
		t.Fatal(err)
	}
	return dir, exe
}

func wantFiles(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	for name, body := range want {
		if got := readFile(t, filepath.Join(dir, name)); got != body {
			t.Errorf("%s holds %q, want %q", name, got, body)
		}
	}
	_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, _ error) error {
		if strings.Contains(path, asideInfix) || strings.Contains(path, "update-") {
			t.Errorf("left behind: %s", path)
		}
		return nil
	})
}

var newRelease = map[string]string{
	"multistreamer.exe": "new exe", "a.dll": "new a", "b.dll": "new b", pluginDir + "/p.dll": "new p",
}

func TestInstallFolderReplacesEverything(t *testing.T) {
	dir, exe := oldInstall(t)
	if err := installFolder(exe, releaseZip(t, newRelease)); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, dir, map[string]string{
		"multistreamer.exe": "new exe", "a.dll": "new a", "b.dll": "new b", pluginDir + "/p.dll": "new p", "mine.txt": "mine",
	})
}

func TestInstallFolderPutsEverythingBackOnFailure(t *testing.T) {
	dir, exe := oldInstall(t)
	rename = func(src, dst string) error {
		if dst == exe && !strings.Contains(src, asideInfix) {
			return errors.New("no")
		}
		return os.Rename(src, dst)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := installFolder(exe, releaseZip(t, newRelease)); err == nil {
		t.Fatal("a failed update reported success")
	}
	wantFiles(t, dir, map[string]string{"multistreamer.exe": "old exe", "a.dll": "old a", pluginDir + "/p.dll": "old p"})
	if _, err := os.Stat(filepath.Join(dir, "b.dll")); err == nil {
		t.Error("b.dll of the failed update is still there")
	}
}

func TestInstallFolderRefusesBadArchives(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no program":     {"a.dll": "new a"},
		"outside folder": {"multistreamer.exe": "new exe", "../evil.dll": "x"},
	} {
		dir, exe := oldInstall(t)
		if err := installFolder(exe, releaseZip(t, files)); err == nil {
			t.Errorf("%s: accepted", name)
		}
		wantFiles(t, dir, map[string]string{"multistreamer.exe": "old exe", "a.dll": "old a"})
	}
}

func TestRemoveAsidesOnlyTakesItsOwn(t *testing.T) {
	dir, exe := oldInstall(t)
	aside := asideName(filepath.Join(dir, pluginDir, "p.dll"))
	keep := filepath.Join(dir, "song.old-1")
	if err := errors.Join(os.WriteFile(aside, nil, 0o600), os.WriteFile(keep, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	removeAsides(exe)
	if _, err := os.Stat(aside); err == nil {
		t.Error("the old library is still there")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("removed a file that is not ours")
	}
}

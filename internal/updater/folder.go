package updater

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// pluginDir holds the GStreamer plugins of a Windows install.
const pluginDir = "gstreamer-1.0"

// installFolder puts every file of the zip beside exe. A Windows install is the
// program and the libraries it was built with, so they only work as a set: when
// one file cannot be replaced, all are put back.
func installFolder(exe, zipPath string) (err error) {
	dir := filepath.Dir(exe)
	staging, err := os.MkdirTemp(dir, "update-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	names, err := extractZip(zipPath, staging)
	if err != nil {
		return err
	}
	base := filepath.Base(exe)
	i := slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, "multistreamer.exe") })
	if i < 0 {
		return fmt.Errorf("multistreamer.exe not found in archive")
	}
	program := names[i]
	names = append(slices.Delete(names, i, i+1), program) // it goes last

	var undo []func()
	defer func() {
		if err != nil {
			for _, f := range slices.Backward(undo) {
				f()
			}
		}
	}()
	var asides []string
	for i, name := range names {
		target := filepath.Join(dir, name)
		if i == len(names)-1 {
			target = filepath.Join(dir, base)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		// Files in use cannot be overwritten, but they can be renamed.
		if _, statErr := os.Lstat(target); statErr == nil {
			aside := asideName(target)
			if err := renameWithSharingRetry(target, aside); err != nil {
				return fmt.Errorf("moving %s aside: %w", name, err)
			}
			undo = append(undo, func() { _ = renameWithSharingRetry(aside, target) })
			asides = append(asides, aside)
		}
		if err := renameWithSharingRetry(filepath.Join(staging, name), target); err != nil {
			return fmt.Errorf("installing %s: %w", name, err)
		}
		undo = append(undo, func() { _ = os.Remove(target) })
	}
	for _, a := range asides {
		_ = os.Remove(a) // those still in use go on a later start
	}
	return nil
}

// extractZip unpacks a release into dir and returns the files' relative paths.
func extractZip(zipPath, dir string) ([]string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) > maxArchiveEntries {
		return nil, fmt.Errorf("the archive holds too many files")
	}
	var names []string
	var total uint64
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		name := filepath.FromSlash(zf.Name)
		if !filepath.IsLocal(name) || !zf.Mode().IsRegular() {
			return nil, fmt.Errorf("the archive holds an unsafe path %q", zf.Name)
		}
		if zf.UncompressedSize64 > maxBinarySize || total+zf.UncompressedSize64 > maxArchiveStream {
			return nil, fmt.Errorf("the archive unpacks to more than the limit")
		}
		total += zf.UncompressedSize64
		dst := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return nil, err
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		err = writeBinary(dst, rc)
		if closeErr := rc.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// removeAsides deletes what earlier updates moved aside in the folder of exe.
func removeAsides(exe string) {
	dir := filepath.Dir(exe)
	removeAside(exe)
	for _, d := range []string{dir, filepath.Join(dir, pluginDir)} {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name, _, ok := strings.Cut(e.Name(), asideInfix)
			if ok && e.Type().IsRegular() && strings.HasSuffix(strings.ToLower(name), ".dll") && isAsideName(name, e.Name()) {
				_ = os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
}

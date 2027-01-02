package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// defaultMusicDir is the user's Music folder, or "" if there is none.
func defaultMusicDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if dir := filepath.Join(home, "Music"); isDir(dir) {
		return dir
	}
	return ""
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// askMusicDir asks for the music folder until it gets one that exists. Just
// pressing Enter picks def.
func askMusicDir(in io.Reader, out io.Writer, def string) (string, error) {
	r := bufio.NewReader(in)
	for {
		if def != "" {
			_, _ = fmt.Fprintf(out, "Where is your music? Press Enter for %s, or type another folder: ", def)
		} else {
			_, _ = fmt.Fprint(out, "Where is your music? Type the folder: ")
		}
		line, err := r.ReadString('\n')
		// "Copy as path" in Windows puts quotes around it.
		dir := strings.TrimSpace(strings.Trim(strings.TrimSpace(line), `"`))
		if dir == "" && err == nil {
			dir = def
		}
		if dir != "" {
			if isDir(dir) {
				return filepath.Abs(dir)
			}
			_, _ = fmt.Fprintf(out, "There is no folder %s\n", dir)
		}
		if err != nil {
			return "", errors.New("no music directory provided")
		}
	}
}

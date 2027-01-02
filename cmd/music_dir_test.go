package cmd

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestAskMusicDir(t *testing.T) {
	def, other := t.TempDir(), t.TempDir()
	missing := filepath.Join(def, "missing")
	for name, c := range map[string]struct{ in, def, want string }{
		"enter takes the default":   {"\n", def, def},
		"another folder":            {other + "\n", def, other},
		"quotes are dropped":        {`"` + other + "\"\r\n", def, other},
		"asks again after a typo":   {missing + "\n" + other + "\n", def, other},
		"asks again without answer": {"\n" + other + "\n", "", other},
		"no newline at the end":     {other, def, other},
		"end of input":              {"", def, ""},
		"typo, then end of input":   {missing + "\n", def, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := askMusicDir(strings.NewReader(c.in), io.Discard, c.def)
			if got != c.want || (err != nil) != (c.want == "") {
				t.Errorf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

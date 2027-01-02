//go:build linux || (windows && cgo)

package gst

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The relays of YouTube Music and Navidrome serve songs like this.
func TestRelayStreamPlaysAndSeeks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(path, pcmWAV(16, 48000, 48000*4), 0o600); err != nil {
		t.Fatal(err)
	}
	ranges := make(chan string, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case ranges <- r.Header.Get("Range"):
		default:
		}
		http.ServeFile(w, r, path)
	}))
	defer srv.Close()
	p, err := newWithSink("fakesink sync=true")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Destroy()
	eos, errs := make(chan struct{}, 1), make(chan error, 4)
	p.OnEOS(func() { eos <- struct{}{} })
	p.OnError(func(e error) { errs <- e })
	start := time.Now()
	p.PlayURI(srv.URL + "/range/secret/song")
	p.Seek(3 * time.Second)
	select {
	case <-eos:
	case err := <-errs:
		t.Fatal(err)
	case <-time.After(15 * time.Second):
		t.Fatal("the stream did not end")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v, so the seek had no effect", took)
	}
	if len(ranges) == 0 {
		t.Error("nothing was requested")
	}
}

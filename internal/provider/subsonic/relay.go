package subsonic

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	relayChunk  = 64 << 10
	relayChunks = 128 // 8 MiB read ahead, about 10 seconds of 24-bit/192 kHz FLAC
)

// Relay serves the server's streams on a loopback address. The audio engine only
// opens local addresses, and this keeps the login out of the URLs it sees.
type Relay struct {
	c    *client
	srv  *http.Server
	base string
}

// NewRelay starts a relay for p. Close it when playback is over.
func NewRelay(p *Provider) (*Relay, error) {
	// Other local users can reach the port, so the path holds a secret.
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	// The engine picks its seekable HTTP source for paths under /range/.
	path := "/range/" + hex.EncodeToString(secret) + "/"
	r := &Relay{c: p.c, base: "http://" + ln.Addr().String() + path}
	r.srv = &http.Server{Handler: http.StripPrefix(path, http.HandlerFunc(r.serve)), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = r.srv.Serve(ln) }()
	return r, nil
}

// Close stops the relay and any running stream.
func (r *Relay) Close() error { return r.srv.Close() }

// Resolve returns the loopback URL for a track.
func (r *Relay) Resolve(t provider.Track) (string, error) {
	id, ok := strings.CutPrefix(t.ID, TrackPrefix)
	if !ok || id == "" {
		return "", errors.New("not a Subsonic track")
	}
	return r.base + hex.EncodeToString([]byte(id)), nil
}

func (r *Relay) serve(w http.ResponseWriter, req *http.Request) {
	id, err := hex.DecodeString(req.URL.Path)
	if err != nil || len(id) == 0 || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
		http.NotFound(w, req)
		return
	}
	// format=raw asks for the original file, never a transcode.
	q := r.c.values(url.Values{"id": {string(id)}, "format": {"raw"}})
	up, err := http.NewRequestWithContext(req.Context(), http.MethodGet, r.c.endpoint("stream")+"?"+q.Encode(), nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadGateway)
		return
	}
	up.Header.Set("Accept-Encoding", "identity")
	if v := req.Header.Get("Range"); v != "" {
		up.Header.Set("Range", v)
	}
	resp, err := r.c.http.Do(up)
	if err != nil {
		http.Error(w, "server unreachable", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	ct := resp.Header.Get("Content-Type")
	// Subsonic reports errors as a document with status 200.
	if strings.Contains(ct, "json") || strings.Contains(ct, "xml") || strings.Contains(ct, "html") {
		http.Error(w, "track unavailable", http.StatusNotFound)
		return
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if req.Method == http.MethodGet {
		readAhead(req.Context(), w, resp.Body)
	}
}

// readAhead copies src to dst through a buffer that rides out short network
// stalls. The caller closes src afterwards, which ends the reader.
func readAhead(ctx context.Context, dst io.Writer, src io.Reader) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	chunks := make(chan []byte, relayChunks)
	go func() {
		defer close(chunks)
		for {
			b := make([]byte, relayChunk)
			n, err := src.Read(b)
			if n > 0 {
				select {
				case chunks <- b[:n]:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for b := range chunks {
		if _, err := dst.Write(b); err != nil {
			return
		}
	}
}

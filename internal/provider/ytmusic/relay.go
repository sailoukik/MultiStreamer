package ytmusic

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	keepSongs    = 3 // the current song, the next one and a spare
	maxSongBytes = 256 << 20
	fetchTimeout = 5 * time.Minute
)

// Relay plays songs by having yt-dlp fetch them into memory and serving them on
// a loopback address, where the audio engine can seek in them. Nothing is
// written to disk.
type Relay struct {
	srv    *http.Server
	base   string
	run    func(ctx context.Context, id string, stdout, stderr io.Writer) error
	ctx    context.Context //nolint:containedctx // ends every fetch when the relay closes
	cancel context.CancelFunc

	mu     sync.Mutex
	songs  []*song          // most recently wanted last
	failed map[string]error // why a song could not be fetched
}

// FindYtDlp returns the yt-dlp to use: the configured one, or the one on PATH.
func FindYtDlp(configured string) (string, error) {
	if configured == "" {
		configured = "yt-dlp"
	}
	path, err := exec.LookPath(configured)
	if err != nil {
		if runtime.GOOS == "windows" {
			return "", errors.New("YouTube Music needs yt-dlp, which was not found; run: winget install yt-dlp.yt-dlp, then open a new terminal")
		}
		return "", errors.New("YouTube Music needs yt-dlp, which was not found; install it or set yt_dlp_path in the config")
	}
	return path, nil
}

// NewRelay starts a relay that fetches songs with the given yt-dlp.
func NewRelay(ytDlp string) (*Relay, error) {
	return newRelay(func(ctx context.Context, id string, stdout, stderr io.Writer) error {
		cmd := exec.CommandContext(ctx, ytDlp, //nolint:gosec // the user's own yt-dlp; id is checked by Resolve
			"--ignore-config", "--no-playlist", "--no-warnings", "--quiet", "--no-progress", "--no-simulate",
			"-f", "bestaudio[acodec=opus]/bestaudio",
			"--print", "before_dl:"+sizeLine+"%(filesize)s %(protocol)s",
			"-o", "-", "--", site+"/watch?v="+id)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		cmd.WaitDelay = 2 * time.Second
		return cmd.Run()
	})
}

func newRelay(run func(context.Context, string, io.Writer, io.Writer) error) (*Relay, error) {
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
	r := &Relay{base: "http://" + ln.Addr().String() + path, run: run, failed: make(map[string]error)}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.srv = &http.Server{Handler: http.StripPrefix(path, http.HandlerFunc(r.serve)), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = r.srv.Serve(ln) }()
	return r, nil
}

// Close stops the relay and every fetch.
func (r *Relay) Close() error {
	r.cancel()
	return r.srv.Close()
}

// Failure returns why a track could not be fetched, or nil.
func (r *Relay) Failure(t provider.Track) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failed[strings.TrimPrefix(t.ID, TrackPrefix)]
}

// Resolve returns the loopback URL for a track and starts fetching it, so that
// an upcoming song is ready when its turn comes.
func (r *Relay) Resolve(t provider.Track) (string, error) {
	id, ok := strings.CutPrefix(t.ID, TrackPrefix)
	if !ok || !videoID.MatchString(id) {
		return "", errors.New("not a YouTube Music track")
	}
	r.song(id)
	return r.base + id, nil
}

// song returns the song from memory, or starts fetching it.
func (r *Relay) song(id string) *song {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := slices.IndexFunc(r.songs, func(s *song) bool { return s.id == id }); i >= 0 {
		s := r.songs[i]
		r.songs = slices.Delete(r.songs, i, i+1)
		if s.failure() == nil {
			r.songs = append(r.songs, s)
			return s
		}
	}
	delete(r.failed, id)
	ctx, cancel := context.WithTimeout(r.ctx, fetchTimeout)
	s := newSong(id, cancel)
	r.songs = append(r.songs, s)
	for i := 0; len(r.songs) > keepSongs && i < len(r.songs)-1; {
		if r.songs[i].readers > 0 {
			i++ // still being played
			continue
		}
		r.songs[i].cancel()
		r.songs = slices.Delete(r.songs, i, i+1)
	}
	go func() {
		defer cancel()
		var stderr sizeReader
		stderr.song = s
		err := r.run(ctx, id, s, &stderr)
		if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
			err = explain(stderr.message(), err)
			r.mu.Lock()
			r.failed[id] = err // before finish, which lets the engine find out
			r.mu.Unlock()
		}
		s.finish(err)
	}()
	return s
}

func explain(msg string, err error) error {
	switch {
	case strings.Contains(msg, "403"), strings.Contains(msg, "not a bot"), strings.Contains(msg, "format is not available"):
		return errors.New("YouTube refused the song. This usually means yt-dlp is out of date; update it and try again")
	case msg != "":
		return fmt.Errorf("yt-dlp: %s", msg)
	}
	return fmt.Errorf("yt-dlp: %w", err)
}

func (r *Relay) serve(w http.ResponseWriter, req *http.Request) {
	id := req.URL.Path
	if !videoID.MatchString(id) || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
		http.NotFound(w, req)
		return
	}
	s := r.song(id)
	r.addReader(s, 1)
	defer r.addReader(s, -1)
	size, err := s.waitSize(req.Context())
	if err != nil {
		http.Error(w, "song unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, req, "", time.Time{}, &songReader{ctx: req.Context(), s: s, size: size})
}

func (r *Relay) addReader(s *song, n int) {
	r.mu.Lock()
	s.readers += n
	r.mu.Unlock()
}

// song is one song, complete or still arriving.
type song struct {
	id      string
	cancel  context.CancelFunc
	readers int // guarded by Relay.mu

	mu      sync.Mutex
	data    []byte
	size    int64         // -1 until known
	done    bool          // no more data will come
	err     error         // set with done
	changed chan struct{} // closed and replaced at every change
}

func newSong(id string, cancel context.CancelFunc) *song {
	return &song{id: id, cancel: cancel, size: -1, changed: make(chan struct{})}
}

// update runs fn under the lock and wakes everyone waiting.
func (s *song) update(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
	close(s.changed)
	s.changed = make(chan struct{})
}

// Write implements io.Writer for the fetched data.
func (s *song) Write(b []byte) (n int, err error) {
	s.update(func() {
		if len(s.data)+len(b) > maxSongBytes {
			err = errors.New("the song is too long to play")
			return
		}
		s.data = append(s.data, b...)
		n = len(b)
	})
	return n, err
}

func (s *song) finish(err error) {
	s.update(func() {
		if err == nil && len(s.data) == 0 {
			err = errors.New("yt-dlp returned no audio")
		}
		s.done, s.err = true, err
		if s.size < 0 {
			s.size = int64(len(s.data))
		}
	})
}

func (s *song) failure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// wait blocks until ready reports true. ready runs under the lock.
func (s *song) wait(ctx context.Context, ready func() bool) error {
	for {
		s.mu.Lock()
		ok, ch := ready(), s.changed
		s.mu.Unlock()
		if ok {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *song) waitSize(ctx context.Context) (size int64, err error) {
	// Waiting for the first data as well catches refusals before the engine is
	// told that the song exists.
	werr := s.wait(ctx, func() bool {
		size, err = s.size, s.err
		return s.done || (s.size >= 0 && len(s.data) > 0)
	})
	return size, errors.Join(werr, err)
}

// songReader reads a song from any position, waiting for data to arrive.
type songReader struct {
	ctx  context.Context //nolint:containedctx // one request
	s    *song
	size int64
	pos  int64
}

func (r *songReader) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		off += r.pos
	case io.SeekEnd:
		off += r.size
	}
	if off < 0 {
		return 0, errors.New("negative position")
	}
	r.pos = off
	return off, nil
}

func (r *songReader) Read(b []byte) (n int, err error) {
	werr := r.s.wait(r.ctx, func() bool {
		if r.pos < int64(len(r.s.data)) {
			n = copy(b, r.s.data[r.pos:])
			return true
		}
		if r.s.done {
			err = io.EOF
			if r.s.err != nil {
				err = r.s.err
			}
			return true
		}
		if r.pos >= r.size {
			err = io.EOF
			return true
		}
		return false
	})
	r.pos += int64(n)
	if werr != nil {
		return n, werr
	}
	return n, err // unwrapped: callers compare it with io.EOF
}

const sizeLine = "multistreamer-size "

// sizeReader takes yt-dlp's stderr: the size line, then any error message.
type sizeReader struct {
	song *song
	buf  bytes.Buffer
	seen bool
}

func (r *sizeReader) Write(b []byte) (int, error) {
	if r.buf.Len() < 64<<10 {
		r.buf.Write(b)
	}
	if !r.seen {
		if _, rest, ok := strings.Cut(r.buf.String(), sizeLine); ok && strings.Contains(rest, "\n") {
			r.seen = true
			f := strings.Fields(rest)
			// Other protocols are repackaged on the way, which changes the size.
			if len(f) >= 2 && f[1] == "https" {
				if n, err := strconv.ParseInt(f[0], 10, 64); err == nil && n > 0 && n <= maxSongBytes {
					r.song.update(func() { r.song.size = n })
				}
			}
		}
	}
	return len(b), nil
}

// message returns the last error line.
func (r *sizeReader) message() string {
	msg := ""
	sc := bufio.NewScanner(&r.buf)
	for sc.Scan() {
		if m, ok := strings.CutPrefix(sc.Text(), "ERROR: "); ok {
			msg = provider.Clean(m)
		}
	}
	return msg
}

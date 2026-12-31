package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

func textRuns(parts ...string) string { // "text" or "text>page"
	var out []string
	for _, p := range parts {
		s, link, _ := strings.Cut(p, ">")
		r := fmt.Sprintf(`{"text":%q}`, s)
		if link != "" {
			r = fmt.Sprintf(`{"text":%q,"navigationEndpoint":{"browseEndpoint":{"browseId":%q}}}`, s, link)
		}
		out = append(out, r)
	}
	return `{"runs":[` + strings.Join(out, ",") + `]}`
}

func col(parts ...string) string {
	return `{"musicResponsiveListItemFlexColumnRenderer":{"text":` + textRuns(parts...) + `}}`
}

func listRow(extra string, cols ...string) string {
	return `{"musicResponsiveListItemRenderer":{"flexColumns":[` + strings.Join(cols, ",") + `]` + extra + `}}`
}

func video(id string) string { return `,"playlistItemData":{"videoId":"` + id + `"}` }

func testProvider(t *testing.T, answer func(endpoint string, body map[string]any) string) *Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		a := answer(strings.TrimPrefix(r.URL.Path, "/youtubei/v1/"), body)
		if a == "" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, a)
	}))
	t.Cleanup(srv.Close)
	p := New()
	p.c.base = srv.URL
	return p
}

func TestSearch(t *testing.T) {
	p := testProvider(t, func(_ string, body map[string]any) string {
		switch body["params"] {
		case onlySongs:
			return `{"contents":[` + strings.Join([]string{
				listRow(video("aaaaaaaaaaa")+`,"badges":[{"x":{"icon":{"iconType":"MUSIC_EXPLICIT_BADGE"}}}]`,
					col("Song"), col("One>UC1", " & ", "Two>UC2", " • ", "Album>MPRE1", " • ", "1:02:03"), col("5M plays")),
				listRow(video("bbbbbbbbbbb"), col("No links"), col("Small artist", " • ", "3:05")),
				listRow("", col("Cannot be played"), col("X>UC3")),
			}, ",") + `]}`
		case onlyAlbums:
			return listRow(`,"navigationEndpoint":{"browseEndpoint":{"browseId":"MPRE1"}}`, col("Album"), col("Album", " • ", "One>UC1", " • ", "1997"))
		case onlyArtists:
			return listRow(`,"navigationEndpoint":{"browseEndpoint":{"browseId":"UC1"}}`, col("One"), col("Artist"))
		}
		return "" // playlists fail
	})
	r, err := p.Search(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tracks) != 2 || len(r.Albums) != 1 || len(r.Artists) != 1 || len(r.Warnings) != 1 {
		t.Fatalf("result = %+v", r)
	}
	a, b := r.Tracks[0], r.Tracks[1]
	if a.ID != "ytm:aaaaaaaaaaa" || a.Artist != "One & Two" || a.Album != "Album" || a.Duration != 3723*time.Second || a.ContentRating != "explicit" {
		t.Errorf("first = %+v", a)
	}
	if b.Artist != "Small artist" || b.Album != "" || b.Duration != 185*time.Second || b.ContentRating != "" {
		t.Errorf("second = %+v", b)
	}
	if al := r.Albums[0]; al.ID != "ytm-album:MPRE1" || al.Artist != "One" || al.ReleaseDate != "1997" {
		t.Errorf("album = %+v", al)
	}
}

func TestAlbumFillsInWhatRowsLeaveOut(t *testing.T) {
	p := testProvider(t, func(_ string, _ map[string]any) string {
		return `{"h":{"musicResponsiveHeaderRenderer":{"title":` + textRuns("OK") + `,"subtitle":` + textRuns("Album", " • ", "1997") +
			`,"straplineTextOne":` + textRuns("Band>UC1") + `}},"rows":[` +
			listRow(video("aaaaaaaaaaa")+`,"index":`+textRuns("7")+`,"fixedColumns":[{"musicResponsiveListItemFixedColumnRenderer":{"text":`+textRuns("4:48")+`}}]`, col("Song"), `{"musicResponsiveListItemFlexColumnRenderer":{}}`, col("2M plays")) + `]}`
	})
	got, err := p.GetAlbumTracks(t.Context(), "ytm-album:MPRE1")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	if g := got[0]; g.Artist != "Band" || g.Album != "OK" || g.ReleaseDate != "1997" || g.TrackNumber != 7 || g.Duration != 288*time.Second {
		t.Errorf("track = %+v", g)
	}
	if _, err := p.GetAlbumTracks(t.Context(), "ytm-album:../x"); err == nil {
		t.Error("a bad ID must be refused")
	}
}

func TestPlaylistReadsEveryPage(t *testing.T) {
	page := func(id, next string) string {
		s := `{"list":[` + listRow(video(id), col(id), col("A>UC1"))
		if next != "" {
			s += `,{"continuationItemRenderer":{"x":{"continuationCommand":{"token":"` + next + `"}}}}`
		}
		return s + `],"suggestions":{"continuationItemRenderer":{"token":"wrong"}}}`
	}
	p := testProvider(t, func(_ string, body map[string]any) string {
		switch body["continuation"] {
		case nil:
			return page("aaaaaaaaaaa", "two")
		case "two":
			return page("bbbbbbbbbbb", "three")
		case "three":
			return page("ccccccccccc", "")
		}
		return ""
	})
	got, err := p.GetPlaylistTracks(t.Context(), "ytm-playlist:VLx1")
	if err != nil || len(got) != 3 {
		t.Fatalf("%d tracks, %v", len(got), err)
	}
}

// testRelay returns a relay that uses run in place of yt-dlp.
func testRelay(t *testing.T, run func(ctx context.Context, id string, out, errs io.Writer) error) *Relay {
	t.Helper()
	r, err := newRelay(run)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func get(t *testing.T, u, byteRange string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, u, nil)
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b
}

func TestRelayServesASongWhileItArrives(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 5000)
	more := make(chan struct{})
	var fetches atomic.Int32
	r := testRelay(t, func(_ context.Context, _ string, out, errs io.Writer) error {
		fetches.Add(1)
		_, _ = fmt.Fprintf(errs, "%s%d https\n", sizeLine, len(data))
		_, _ = out.Write(data[:1000])
		<-more
		_, err := out.Write(data[1000:])
		return err
	})
	u, err := r.Resolve(provider.Track{ID: "ytm:aaaaaaaaaaa"})
	if err != nil {
		t.Fatal(err)
	}
	if code, b := get(t, u, "bytes=0-99"); code != http.StatusPartialContent || !bytes.Equal(b, data[:100]) {
		t.Fatalf("start: %d, %d bytes", code, len(b))
	}
	time.AfterFunc(50*time.Millisecond, func() { close(more) })
	if code, b := get(t, u, "bytes=40000-"); code != http.StatusPartialContent || !bytes.Equal(b, data[40000:]) {
		t.Fatalf("seek ahead: %d, %d bytes", code, len(b))
	}
	if code, b := get(t, u, ""); code != http.StatusOK || !bytes.Equal(b, data) {
		t.Fatalf("whole: %d, %d bytes", code, len(b))
	}
	if n := fetches.Load(); n != 1 {
		t.Errorf("fetched %d times", n)
	}
}

func TestRelayReportsFailuresAndRetries(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	r := testRelay(t, func(_ context.Context, _ string, out, errs io.Writer) error {
		if fail.Load() {
			_, _ = io.WriteString(errs, "ERROR: unable to download video data: HTTP Error 403: Forbidden\n")
			return errors.New("exit status 1")
		}
		_, err := out.Write([]byte("audio")) // no size line, as for repackaged streams
		return err
	})
	tr := provider.Track{ID: "ytm:aaaaaaaaaaa"}
	u, _ := r.Resolve(tr)
	if code, _ := get(t, u, ""); code != http.StatusNotFound {
		t.Fatalf("status %d", code)
	}
	if err := r.Failure(tr); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("reason = %v", err)
	}
	fail.Store(false)
	if code, b := get(t, u, ""); code != http.StatusOK || string(b) != "audio" {
		t.Fatalf("retry: %d %q", code, b)
	}
	if err := r.Failure(tr); err != nil {
		t.Errorf("still failed: %v", err)
	}
}

func TestRelayDropsOldSongsAndRefusesOthers(t *testing.T) {
	stopped := make(chan string, 8)
	r := testRelay(t, func(ctx context.Context, id string, _, _ io.Writer) error {
		<-ctx.Done()
		stopped <- id
		return ctx.Err()
	})
	for _, id := range []string{"aaaaaaaaaaa", "bbbbbbbbbbb", "ccccccccccc", "ddddddddddd"} {
		if _, err := r.Resolve(provider.Track{ID: TrackPrefix + id}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case id := <-stopped:
		if id != "aaaaaaaaaaa" {
			t.Errorf("stopped %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the oldest fetch still runs")
	}
	for _, id := range []string{"ytm:--exec=rm x", "ytm:short", "local:/a", "ytm:"} {
		if _, err := r.Resolve(provider.Track{ID: id}); err == nil {
			t.Errorf("%q accepted", id)
		}
	}
	if code, _ := get(t, strings.Replace(r.base, "/range/", "/range/0", 1)+"aaaaaaaaaaa", ""); code != http.StatusNotFound {
		t.Errorf("wrong secret: %d", code)
	}
}

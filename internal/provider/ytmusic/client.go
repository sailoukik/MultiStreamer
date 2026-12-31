// Package ytmusic adds YouTube Music without an account: search and browsing
// through the API of its web player, and playback through yt-dlp.
package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	site          = "https://music.youtube.com"
	clientVersion = "1.20261201.01.00"
	maxResponse   = 16 << 20
	maxPages      = 20 // of about 100 tracks each
)

type client struct {
	base string
	http *http.Client
}

func newClient() *client {
	return &client{base: site, http: &http.Client{Timeout: 20 * time.Second}}
}

// call posts to one API endpoint. query holds optional URL parameters.
func (c *client) call(ctx context.Context, endpoint string, query url.Values, body map[string]any) (any, error) {
	req := map[string]any{"context": map[string]any{
		"client": map[string]any{"clientName": "WEB_REMIX", "clientVersion": clientVersion, "hl": "en"},
	}}
	maps.Copy(req, body)
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("prettyPrint", "false")
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/youtubei/v1/"+endpoint+"?"+query.Encode(), bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", site)
	r.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.http.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("YouTube Music cannot be reached")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube Music answered %d", resp.StatusCode)
	}
	var out any
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&out); err != nil {
		return nil, errors.New("YouTube Music sent an unreadable answer")
	}
	return out, nil
}

// The answers describe a web page, deeply nested and often rearranged, so the
// code looks for the parts it knows by name instead of following fixed paths.

// find returns every value stored under key, in document order.
func find(v any, key string) []any {
	var out []any
	switch v := v.(type) {
	case map[string]any:
		if x, ok := v[key]; ok {
			return []any{x}
		}
		for _, k := range sortedKeys(v) {
			out = append(out, find(v[k], key)...)
		}
	case []any:
		for _, x := range v {
			out = append(out, find(x, key)...)
		}
	}
	return out
}

// at follows object keys and returns nil when one is missing.
func at(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

func str(v any) string { s, _ := v.(string); return s }

func firstStr(v any, key string) string {
	for _, x := range find(v, key) {
		if s := str(x); s != "" {
			return s
		}
	}
	return ""
}

// run is a piece of text, with the page it links to if any.
type run struct{ text, link string }

func runs(v any) []run {
	list, _ := at(v, "runs").([]any)
	out := make([]run, 0, len(list))
	for _, r := range list {
		out = append(out, run{str(at(r, "text")), firstStr(r, "browseId")})
	}
	return out
}

func text(v any) string {
	var sb strings.Builder
	for _, r := range runs(v) {
		sb.WriteString(r.text)
	}
	return provider.Clean(sb.String())
}

var (
	clock    = regexp.MustCompile(`^(\d+:)?\d{1,2}:\d{2}$`)
	fourYear = regexp.MustCompile(`^(19|20)\d{2}$`)
	videoID  = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	pageID   = regexp.MustCompile(`^[A-Za-z0-9_-]{2,200}$`)
)

func parseClock(s string) time.Duration {
	if !clock.MatchString(s) {
		return 0
	}
	total := 0
	for part := range strings.SplitSeq(s, ":") {
		n, _ := strconv.Atoi(part)
		total = total*60 + n
	}
	return time.Duration(total) * time.Second
}

// byline is a line such as "Artist, Artist • Album • 4:48", in any order.
type byline struct {
	artist, album, year string
	length              time.Duration
}

func parseByline(rs []run) byline {
	var b byline
	var groups [][]run
	groups = append(groups, nil)
	for _, r := range rs {
		if strings.TrimSpace(r.text) == "•" {
			groups = append(groups, nil)
			continue
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], r)
	}
	var plain []string
	for _, g := range groups {
		var sb strings.Builder
		link := ""
		for _, r := range g {
			sb.WriteString(r.text)
			if link == "" {
				link = r.link
			}
		}
		s := provider.Clean(strings.TrimSpace(sb.String()))
		switch {
		case s == "":
		case clock.MatchString(s):
			b.length = parseClock(s)
		case fourYear.MatchString(s):
			b.year = s
		case strings.HasPrefix(link, "MPRE"):
			b.album = s
		case strings.HasPrefix(link, "UC"):
			if b.artist == "" {
				b.artist = s
			}
		case strings.HasSuffix(s, " plays"), strings.HasSuffix(s, " views"),
			s == "Song", s == "Video", s == "Album", s == "Single", s == "EP", s == "Playlist":
		default:
			plain = append(plain, s)
		}
	}
	// Smaller artists have no page to link to.
	if b.artist == "" && len(plain) > 0 {
		b.artist = plain[0]
	}
	return b
}

// row is one line of a list: a song, album, artist or playlist.
type row struct {
	title, page, video string
	byline
	number int
	art    string
	clean  bool // not marked explicit
}

func parseRow(v any) row {
	var r row
	var line []run
	cols, _ := at(v, "flexColumns").([]any)
	for i, c := range cols {
		t := at(c, "musicResponsiveListItemFlexColumnRenderer", "text")
		if i == 0 {
			r.title = text(t)
			continue
		}
		if len(line) > 0 {
			line = append(line, run{text: "•"})
		}
		line = append(line, runs(t)...)
	}
	r.byline = parseByline(line)
	fixed, _ := at(v, "fixedColumns").([]any)
	for _, c := range fixed {
		if d := parseClock(text(at(c, "musicResponsiveListItemFixedColumnRenderer", "text"))); d > 0 {
			r.length = d
		}
	}
	r.video = str(at(v, "playlistItemData", "videoId"))
	r.page = str(at(v, "navigationEndpoint", "browseEndpoint", "browseId"))
	r.number, _ = strconv.Atoi(text(at(v, "index")))
	r.art = artwork(at(v, "thumbnail"))
	r.clean = !explicit(at(v, "badges"))
	return r
}

func explicit(badges any) bool { return firstStr(badges, "iconType") == "MUSIC_EXPLICIT_BADGE" }

var artSize = regexp.MustCompile(`=w\d+-h\d+`)

// artwork returns the largest picture, at a size that suits a cover.
func artwork(v any) string {
	for _, l := range find(v, "thumbnails") {
		list, _ := l.([]any)
		if len(list) == 0 {
			continue
		}
		u := str(at(list[len(list)-1], "url"))
		if strings.HasPrefix(u, "https://") {
			return artSize.ReplaceAllString(u, "=w544-h544")
		}
	}
	return ""
}

func (r row) track() (provider.Track, bool) {
	if !videoID.MatchString(r.video) || r.title == "" {
		return provider.Track{}, false // also songs YouTube Music lists but cannot play
	}
	t := provider.Track{
		ID: TrackPrefix + r.video, Title: r.title, Artist: r.artist, Album: r.album,
		Duration: r.length, TrackNumber: r.number, ReleaseDate: r.year,
		ArtworkURL: r.art, LocalFormat: "OPUS",
	}
	if !r.clean {
		t.ContentRating = "explicit"
	}
	return t, true
}

func rows(v any) []row {
	found := find(v, "musicResponsiveListItemRenderer")
	out := make([]row, len(found))
	for i, f := range found {
		out[i] = parseRow(f)
	}
	return out
}

func tracks(rs []row) []provider.Track {
	var out []provider.Track
	for _, r := range rs {
		if t, ok := r.track(); ok {
			out = append(out, t)
		}
	}
	return out
}

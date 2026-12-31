// Package subsonic is a music source for Navidrome and other servers that speak
// the Subsonic API. Streams are requested in their original format.
package subsonic

import (
	"context"
	"crypto/md5" //nolint:gosec // the Subsonic API defines its token as an MD5 hash
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

const (
	apiVersion   = "1.16.1"
	clientName   = "multistreamer"
	maxBodyBytes = 64 << 20
)

// Credentials identify a user on a server. Token is md5(password+Salt), so the
// password itself is never stored.
type Credentials struct {
	URL, User, Token, Salt string
}

// NewCredentials derives credentials from a password.
func NewCredentials(server, user, password string) (Credentials, error) {
	base, err := parseServerURL(server)
	if err != nil {
		return Credentials{}, err
	}
	if user == "" || password == "" {
		return Credentials{}, errors.New("user name and password are required")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return Credentials{}, err
	}
	c := Credentials{URL: base.String(), User: user, Salt: hex.EncodeToString(salt)}
	sum := md5.Sum([]byte(password + c.Salt)) //nolint:gosec // see the import
	c.Token = hex.EncodeToString(sum[:])
	return c, nil
}

func parseServerURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("server address must look like https://music.example.com")
	}
	return u, nil
}

type client struct {
	base  *url.URL
	creds Credentials
	http  *http.Client
}

func newClient(c Credentials) (*client, error) {
	base, err := parseServerURL(c.URL)
	if err != nil {
		return nil, err
	}
	if c.User == "" || c.Token == "" || c.Salt == "" {
		return nil, errors.New("not logged in to a Subsonic server")
	}
	return &client{base: base, creds: c, http: &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			ForceAttemptHTTP2:     true,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       90 * time.Second,
		},
		// Requests carry credentials, so they never follow a redirect away from
		// the server the user chose.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *client) values(params url.Values) url.Values {
	v := url.Values{"u": {c.creds.User}, "t": {c.creds.Token}, "s": {c.creds.Salt},
		"v": {apiVersion}, "c": {clientName}, "f": {"json"}}
	maps.Copy(v, params)
	return v
}

func (c *client) endpoint(method string) string {
	return c.base.String() + "/rest/" + method + ".view"
}

// cleanErr drops the request URL from HTTP errors: stream URLs hold credentials.
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string {
	switch e.Code {
	case 40:
		return "wrong user name or password"
	case 41:
		return "this server does not accept token logins for this user (common with LDAP accounts)"
	case 70:
		return "not found on the server"
	}
	return "server error: " + provider.Clean(e.Message)
}

// call posts an API request, which keeps credentials out of server access logs,
// and decodes the response body into out.
func (c *client) call(ctx context.Context, method string, params url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(method), strings.NewReader(c.values(params).Encode()))
	if err != nil {
		return cleanErr(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return cleanErr(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 == 3 {
		return errors.New("the server redirects to another address; log in again with that address")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return cleanErr(err)
	}
	return decode(body, out)
}

func decode(body []byte, out any) error {
	var env struct {
		Response json.RawMessage `json:"subsonic-response"`
	}
	var head struct {
		Status string    `json:"status"`
		Error  *apiError `json:"error"`
	}
	if json.Unmarshal(body, &env) != nil || len(env.Response) == 0 || json.Unmarshal(env.Response, &head) != nil {
		return errors.New("this address does not answer like a Subsonic server")
	}
	if head.Error != nil {
		return head.Error
	}
	if head.Status != "ok" {
		return errors.New("the server reported a failure without details")
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Response, out); err != nil {
		return errors.New("the server sent a response MultiStreamer cannot read")
	}
	return nil
}

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/vault"
)

const spotifyScopes = "playlist-read-private playlist-read-collaborative user-read-playback-state user-modify-playback-state user-library-read user-follow-read"
const authEndpoint = "https://accounts.spotify.com"
const apiEndpoint = "https://api.spotify.com/v1"

type spotifyToken struct {
	Access   string    `json:"access_token"`
	Refresh  string    `json:"refresh_token"`
	Lifetime int64     `json:"expires_in,omitempty"`
	Expires  time.Time `json:"expires_at"`
	ClientID string    `json:"client_id"`
}

type spotifyClient struct {
	art                 *artwork
	lyricsMu            sync.Mutex
	lyricTrack          string
	lyrics              []lyricLine
	http                *http.Client
	apiURL, accountsURL string
	mu                  sync.Mutex
	token               spotifyToken
	read                func() ([]byte, error)
	write               func([]byte) error
	remove              func() error
}

// caTransport trusts the system roots plus the card's cacert.pem: the Q2 has
// no CA bundle of its own.
func caTransport(dir string) (*http.Transport, error) {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if data, err := os.ReadFile(filepath.Join(dir, "cacert.pem")); err == nil {
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid CA certificates")
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return transport, nil
}

func newSpotifyClient(dir string) (*spotifyClient, error) {
	transport, err := caTransport(dir)
	if err != nil {
		return nil, err
	}
	return &spotifyClient{
		http: &http.Client{Transport: transport, Timeout: 8 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
		apiURL: apiEndpoint, accountsURL: authEndpoint, read: vault.Get, write: vault.Put, remove: vault.Delete,
	}, nil
}

type responseError int

func (e responseError) Error() string {
	switch int(e) {
	case 400:
		return "Spotify refused that request"
	case 401:
		return "Sign in to Spotify again"
	case 403:
		return "Spotify denied access. Check Premium and your app allowlist"
	case 404:
		return "Spotify device or item unavailable"
	case 429:
		return "Spotify is rate limiting requests. Try again shortly"
	default:
		return fmt.Sprintf("Spotify request failed (%d)", int(e))
	}
}

func (c *spotifyClient) request(ctx context.Context, method, target, body, contentType, access string, dst any) (int, error) {
	var input io.Reader
	if body != "" {
		input = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, input)
	if err != nil {
		return 0, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, errors.New("Could not reach Spotify")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, responseError(resp.StatusCode)
	}
	if dst != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst); err != nil {
			return resp.StatusCode, errors.New("Spotify returned an unreadable response")
		}
	}
	return resp.StatusCode, nil
}

func (c *spotifyClient) exchange(ctx context.Context, id string, form url.Values, oldRefresh string) (spotifyToken, error) {
	form.Set("client_id", id)
	var t spotifyToken
	if _, err := c.request(ctx, "POST", c.accountsURL+"/api/token", form.Encode(), "application/x-www-form-urlencoded", "", &t); err != nil {
		return t, err
	}
	if t.Refresh == "" {
		t.Refresh = oldRefresh
	}
	if t.Access == "" || t.Refresh == "" || t.Lifetime <= 0 {
		return t, errors.New("Spotify did not issue a complete login")
	}
	t.ClientID = id
	t.Expires = time.Now().Add(time.Duration(t.Lifetime) * time.Second)
	t.Lifetime = 0
	b, err := json.Marshal(t)
	if err != nil {
		return t, err
	}
	if err := c.write(b); err != nil {
		return t, fmt.Errorf("Could not save Spotify login in Vault: %w", err)
	}
	return t, nil
}

func (c *spotifyClient) authorize(ctx context.Context, id, redirect, code, verifier string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, err := c.exchange(ctx, id, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}}, "")
	if err == nil {
		c.token = t
	}
	return err
}

func (c *spotifyClient) getSaved(id string) (spotifyToken, error) {
	if c.token.ClientID == id && c.token.Refresh != "" {
		return c.token, nil
	}
	b, err := c.read()
	if err != nil {
		return spotifyToken{}, err
	}
	var t spotifyToken
	if json.Unmarshal(b, &t) != nil || t.ClientID != id || t.Refresh == "" {
		return t, errors.New("Sign in with the configured Spotify client ID")
	}
	c.token = t
	return t, nil
}

func (c *spotifyClient) signedIn(id string) bool {
	if id == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.getSaved(id)
	return err == nil
}

func (c *spotifyClient) signOut() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.remove(); err != nil {
		return err
	}
	c.token = spotifyToken{}
	return nil
}

func (c *spotifyClient) credential(ctx context.Context, id, rejected string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, err := c.getSaved(id)
	if errors.Is(err, vault.ErrNone) {
		return "", errors.New("Sign in under Spotify settings")
	}
	if err != nil {
		return "", err
	}
	if t.Access != "" && t.Access != rejected && time.Until(t.Expires) > 30*time.Second {
		return t.Access, nil
	}
	next, err := c.exchange(ctx, id, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}}, t.Refresh)
	if err != nil {
		return "", err
	}
	c.token = next
	return next.Access, nil
}

func (c *spotifyClient) call(ctx context.Context, id, method, path string, q url.Values, body, dst any) (int, error) {
	access, err := c.credential(ctx, id, "")
	if err != nil {
		return 0, err
	}
	var data []byte
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return 0, err
		}
	}
	target := c.apiURL + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	status, err := c.request(ctx, method, target, string(data), "application/json", access, dst)
	if status != http.StatusUnauthorized {
		return status, err
	}
	access, err = c.credential(ctx, id, access)
	if err != nil {
		return status, err
	}
	return c.request(ctx, method, target, string(data), "application/json", access, dst)
}

package spotweb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	authorizeURL = "https://accounts.spotify.com/authorize"
	tokenURL     = "https://accounts.spotify.com/api/token"
	// Scopes read the library, followed artists and the account's playlists, and start playback:
	// Soloist can't start a list from its middle.
	Scopes = "user-library-read user-follow-read playlist-read-private user-modify-playback-state"
)

// Auth signs in with the user's own Spotify app by Authorization Code with PKCE: no client
// secret, and the verifier never leaves this device.
type Auth struct {
	ClientID string
	Redirect string
	HTTP     *http.Client
	TokenURL string
}

// Tokens are one sign-in's tokens. Spotify ends a refresh token 180 days after the sign-in,
// whatever is refreshed since.
type Tokens struct {
	Access   string
	Refresh  string
	Lifetime time.Duration // the access token's
}

// NewVerifier is a fresh PKCE code verifier.
func NewVerifier() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// AuthorizeURL is the page where the user approves, which returns to Redirect with a code.
func (a Auth) AuthorizeURL(state, verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {a.ClientID}, "response_type": {"code"}, "redirect_uri": {a.Redirect},
		"state": {state}, "scope": {Scopes}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	return authorizeURL + "?" + q.Encode()
}

func (a Auth) token(ctx context.Context, form url.Values) (Tokens, error) {
	endpoint := a.TokenURL
	if endpoint == "" {
		endpoint = tokenURL
	}
	form.Set("client_id", a.ClientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return Tokens{}, errOffline
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Tokens{}, err
	}
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
		Error   string
	}
	json.Unmarshal(body, &out)
	switch {
	case out.Error == "invalid_grant":
		return Tokens{}, ErrSignedOut
	case resp.StatusCode != http.StatusOK || out.Access == "":
		return Tokens{}, fmt.Errorf("Spotify sign-in failed (%d %s)", resp.StatusCode, out.Error)
	}
	return Tokens{Access: out.Access, Refresh: out.Refresh, Lifetime: time.Duration(out.Expires) * time.Second}, nil
}

// Exchange turns the code Spotify returned into tokens.
func (a Auth) Exchange(ctx context.Context, code, verifier string) (Tokens, error) {
	return a.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {a.Redirect}, "code_verifier": {verifier}})
}

// Refresh gets a new access token. Spotify may send a new refresh token, after which the old
// one no longer works: save the returned one before using the access token.
func (a Auth) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	t, err := a.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	if err == nil && t.Refresh == "" {
		t.Refresh = refresh
	}
	return t, err
}

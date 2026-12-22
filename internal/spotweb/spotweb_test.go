package spotweb

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fake serves canned JSON by path and records each request's path and query.
type fake struct {
	t     *testing.T
	seen  []string
	reply func(r *http.Request) (int, string)
}

func (f *fake) client() (*Client, func()) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.seen = append(f.seen, r.URL.Path+"?"+r.URL.RawQuery)
		if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Bearer ") {
			f.t.Errorf("no bearer token on %s", r.URL.Path)
		}
		code, body := f.reply(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, body)
	}))
	c := &Client{HTTP: s.Client(), API: s.URL, Sleep: func(time.Duration) {},
		Token: func(context.Context, bool) (string, error) { return "tok", nil }}
	return c, s.Close
}

func serve(t *testing.T, body string) (*fake, *Client, func()) {
	f := &fake{t: t, reply: func(*http.Request) (int, string) { return 200, body }}
	c, done := f.client()
	return f, c, done
}

func TestLikedRowsCarryTheirIndexAndACursor(t *testing.T) {
	f, c, done := serve(t, `{"total":120,"items":[
		{"track":{"uri":"spotify:track:a","name":"Hello","artists":[{"name":"Adele"}]}},
		{"track":{"uri":"spotify:track:b","name":"Duo","artists":[{"name":"One"},{"name":"Two"}]}}]}`)
	defer done()
	p, err := c.Browse(context.Background(), "liked", []string{"50"})
	if err != nil {
		t.Fatal(err)
	}
	if f.seen[0] != "/me/tracks?limit=50&offset=50" {
		t.Fatalf("asked %q", f.seen[0])
	}
	if len(p.Rows) != 2 || p.Cursor != "52" {
		t.Fatalf("page = %#v", p)
	}
	r := p.Rows[1]
	if r.Kind != "track" || r.URI != "spotify:track:b" || r.Title != "Duo" || r.Subtitle != "One, Two" || r.Context != LikedContext || r.Position != "51" {
		t.Fatalf("row = %#v", r)
	}
}

func TestLastPageHasNoCursor(t *testing.T) {
	_, c, done := serve(t, `{"total":1,"items":[{"track":{"uri":"spotify:track:a","name":"x","artists":[]}}]}`)
	defer done()
	p, _ := c.Browse(context.Background(), "liked", nil)
	if p.Cursor != "" {
		t.Fatalf("cursor = %q", p.Cursor)
	}
}

func TestPlaylistItemsReadBothShapesAndSkipWhatIsNotATrack(t *testing.T) {
	f, c, done := serve(t, `{"total":4,"items":[
		{"item":{"uri":"spotify:track:new","name":"New","artists":[{"name":"N"}]}},
		{"track":{"uri":"spotify:track:old","name":"Old","artists":[{"name":"O"}]}},
		{"item":null},
		{"item":{"uri":"spotify:episode:e","name":"Talk"}}]}`)
	defer done()
	p, err := c.Browse(context.Background(), "playlist", []string{"spotify:playlist:PL1", ""})
	if err != nil {
		t.Fatal(err)
	}
	if f.seen[0] != "/playlists/PL1/items?limit=50&offset=0" {
		t.Fatalf("asked %q", f.seen[0])
	}
	if len(p.Rows) != 2 || p.Rows[0].Position != "0" || p.Rows[1].Position != "1" || p.Rows[1].URI != "spotify:track:old" || p.Rows[0].Context != "spotify:playlist:PL1" {
		t.Fatalf("rows = %#v", p.Rows)
	}
}

func TestPlaylistsListOwnersAndNoPosition(t *testing.T) {
	_, c, done := serve(t, `{"total":1,"items":[{"uri":"spotify:playlist:P","name":"Mix","owner":{"display_name":"Sam"}}]}`)
	defer done()
	p, _ := c.Browse(context.Background(), "playlists", nil)
	if r := p.Rows[0]; r.Kind != "playlist" || r.Title != "Mix" || r.Subtitle != "Sam" || r.Position != "" || r.Context != "" {
		t.Fatalf("row = %#v", r)
	}
}

func TestAlbumTracksAndSavedAlbums(t *testing.T) {
	f, c, done := serve(t, `{"total":2,"items":[{"uri":"spotify:track:t","name":"T","artists":[{"name":"A"}]},
		{"album":{"uri":"spotify:album:al","name":"25","artists":[{"name":"Adele"}]}}]}`)
	defer done()
	p, _ := c.Browse(context.Background(), "album", []string{"spotify:album:AL9"})
	if f.seen[0] != "/albums/AL9/tracks?limit=50&offset=0" || p.Rows[0].Context != "spotify:album:AL9" || p.Rows[0].Position != "0" {
		t.Fatalf("album: %q %#v", f.seen[0], p.Rows)
	}
	p, _ = c.Browse(context.Background(), "albums", nil)
	if f.seen[1] != "/me/albums?limit=50&offset=0" || len(p.Rows) != 1 || p.Rows[0].Kind != "album" || p.Rows[0].Subtitle != "Adele" {
		t.Fatalf("albums: %q %#v", f.seen[1], p.Rows)
	}
}

func TestFollowedArtistsPageByTheAfterCursor(t *testing.T) {
	f, c, done := serve(t, `{"artists":{"items":[{"id":"x1","uri":"spotify:artist:x1","name":"Adele"}],"cursors":{"after":"x1"}}}`)
	defer done()
	p, _ := c.Browse(context.Background(), "artists", []string{"zz"})
	if f.seen[0] != "/me/following?after=zz&limit=50&type=artist" || p.Cursor != "x1" || p.Rows[0].Kind != "artist" || p.Rows[0].Title != "Adele" {
		t.Fatalf("%q %#v", f.seen[0], p)
	}
}

func TestArtistListsAlbumsOnly(t *testing.T) {
	f, c, done := serve(t, `{"total":1,"items":[{"uri":"spotify:album:al","name":"30","artists":[{"name":"Adele"}]}]}`)
	defer done()
	p, _ := c.Browse(context.Background(), "artist", []string{"spotify:artist:AR"})
	if f.seen[0] != "/artists/AR/albums?include_groups=album%2Csingle&limit=10&offset=0" || p.Rows[0].Kind != "album" {
		t.Fatalf("%q %#v", f.seen[0], p.Rows)
	}
}

func TestSearchOneKindAsksTenRows(t *testing.T) {
	f, c, done := serve(t, `{"tracks":{"total":35,"items":[{"uri":"spotify:track:a","name":"Рок","artists":[{"name":"Кино"}]}]}}`)
	defer done()
	p, err := c.Browse(context.Background(), "search", []string{"tracks", "рок", "10"})
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(strings.SplitN(f.seen[0], "?", 2)[1])
	if q.Get("q") != "рок" || q.Get("type") != "track" || q.Get("limit") != "10" || q.Get("offset") != "10" {
		t.Fatalf("query = %v", q)
	}
	if p.Cursor != "" || p.Rows[0].Title != "Рок" || p.Rows[0].Context != "" || p.Rows[0].Position != "" {
		t.Fatalf("a short page is the last: %#v", p)
	}
}

// Spotify's search total is only a guess that grows page by page (13, 17, 26 … for one term).
func TestSearchPagesOnWhileFullWhateverTheTotal(t *testing.T) {
	item := `{"uri":"spotify:track:a","name":"x","artists":[]}`
	_, c, done := serve(t, `{"tracks":{"total":17,"items":[`+strings.Repeat(item+",", 9)+item+`]}}`)
	defer done()
	for from, want := range map[string]string{"10": "20", "980": "990", "990": ""} {
		if p, err := c.Browse(context.Background(), "search", []string{"tracks", "x", from}); err != nil || p.Cursor != want {
			t.Errorf("from %s: cursor %q, want %q (%v)", from, p.Cursor, want, err)
		}
	}
}

func TestSearchAllIsOneRequestAndSkipsEmptyEntries(t *testing.T) {
	f, c, done := serve(t, `{"tracks":{"total":90,"items":[
		{"uri":"spotify:track:1","name":"a","artists":[]},{"uri":"spotify:track:2","name":"b","artists":[]},
		{"uri":"spotify:track:3","name":"c","artists":[]},{"uri":"spotify:track:4","name":"d","artists":[]}]},
		"albums":{"total":0,"items":[]},
		"artists":{"total":1,"items":[{"uri":"spotify:artist:x","name":"Adele"}]},
		"playlists":{"total":9,"items":[null,{"uri":"spotify:playlist:p","name":"This Is","owner":{"display_name":"S"}}]}}`)
	defer done()
	s, err := c.SearchAll(context.Background(), "adele", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.seen) != 1 || !strings.Contains(f.seen[0], "type=track%2Calbum%2Cartist%2Cplaylist") {
		t.Fatalf("requests = %v", f.seen)
	}
	if len(s) != 3 || s[0].Kind != "artists" || s[1].Kind != "tracks" || s[2].Kind != "playlists" {
		t.Fatalf("an exact artist match leads and empty kinds are left out: %#v", s)
	}
	if len(s[1].Rows) != 3 || !s[1].More || s[0].More || len(s[2].Rows) != 1 || !s[2].More {
		t.Fatalf("sections = %#v", s)
	}
}

func TestBrowseRejectsWhatItDoesNotKnow(t *testing.T) {
	_, c, done := serve(t, `{}`)
	defer done()
	for _, tc := range [][]string{{"nope"}, {"playlist", "spotify:album:x"}, {"liked", "abc"}, {"search", "videos", "x"}, {"search", "tracks", ""}} {
		if _, err := c.Browse(context.Background(), tc[0], tc[1:]); !errors.Is(err, ErrBad) {
			t.Errorf("%v: err = %v", tc, err)
		}
	}
}

func TestAnExpiredTokenIsRefreshedOnce(t *testing.T) {
	n := 0
	f := &fake{t: t, reply: func(r *http.Request) (int, string) {
		if n++; r.Header.Get("Authorization") == "Bearer old" {
			return 401, `{"error":{"status":401}}`
		}
		return 200, `{"total":0,"items":[]}`
	}}
	c, done := f.client()
	defer done()
	var fresh []bool
	c.Token = func(_ context.Context, again bool) (string, error) {
		fresh = append(fresh, again)
		if again {
			return "new", nil
		}
		return "old", nil
	}
	if _, err := c.Browse(context.Background(), "liked", nil); err != nil || n != 2 || len(fresh) != 2 || !fresh[1] {
		t.Fatalf("err %v, %d requests, token calls %v", err, n, fresh)
	}
}

func TestQuotaIsNotRetriedButARateLimitIs(t *testing.T) {
	n := 0
	f := &fake{t: t, reply: func(*http.Request) (int, string) {
		n++
		return 429, `{"error":{"status":429,"reason":"QUOTA_EXCEEDED"}}`
	}}
	c, done := f.client()
	if _, err := c.Browse(context.Background(), "liked", nil); !errors.Is(err, ErrQuota) || n != 1 {
		t.Fatalf("quota: err %v after %d requests", err, n)
	}
	done()
	n = 0
	var slept []time.Duration
	f = &fake{t: t, reply: func(*http.Request) (int, string) {
		if n++; n < 3 {
			return 429, `{"error":{"status":429}}`
		}
		return 200, `{"total":0,"items":[]}`
	}}
	c, done = f.client()
	defer done()
	c.Sleep = func(d time.Duration) { slept = append(slept, d) }
	if _, err := c.Browse(context.Background(), "liked", nil); err != nil || n != 3 || len(slept) != 2 {
		t.Fatalf("rate limit: err %v after %d requests, slept %v", err, n, slept)
	}
}

func TestAuthorizeURLCarriesThePKCEChallenge(t *testing.T) {
	a := Auth{ClientID: "cid", Redirect: "https://example.test/cb"}
	verifier := NewVerifier()
	if len(verifier) < 43 {
		t.Fatalf("verifier %q is too short", verifier)
	}
	u, _ := url.Parse(a.AuthorizeURL("st8", verifier))
	q := u.Query()
	sum := sha256.Sum256([]byte(verifier))
	if u.Host != "accounts.spotify.com" || q.Get("client_id") != "cid" || q.Get("response_type") != "code" ||
		q.Get("redirect_uri") != "https://example.test/cb" || q.Get("state") != "st8" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatalf("url = %s", u)
	}
	if q.Get("scope") != "user-library-read user-follow-read playlist-read-private user-modify-playback-state" {
		t.Fatalf("scope = %q", q.Get("scope"))
	}
}

func tokenServer(t *testing.T, code int, body string, form *url.Values) (Auth, func()) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		*form = r.PostForm
		w.WriteHeader(code)
		io.WriteString(w, body)
	}))
	return Auth{ClientID: "cid", Redirect: "https://example.test/cb", HTTP: s.Client(), TokenURL: s.URL}, s.Close
}

func TestExchangeSendsTheVerifier(t *testing.T) {
	var form url.Values
	a, done := tokenServer(t, 200, `{"access_token":"A","refresh_token":"R","expires_in":3600}`, &form)
	defer done()
	tok, err := a.Exchange(context.Background(), "the-code", "the-verifier")
	if err != nil || tok.Access != "A" || tok.Refresh != "R" || tok.Lifetime != time.Hour {
		t.Fatalf("%v %#v", err, tok)
	}
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "the-code" || form.Get("code_verifier") != "the-verifier" ||
		form.Get("client_id") != "cid" || form.Get("redirect_uri") != "https://example.test/cb" {
		t.Fatalf("form = %v", form)
	}
}

func TestRefreshKeepsTheOldTokenUnlessANewOneComes(t *testing.T) {
	var form url.Values
	a, done := tokenServer(t, 200, `{"access_token":"A2","expires_in":3600}`, &form)
	tok, err := a.Refresh(context.Background(), "R1")
	if err != nil || tok.Refresh != "R1" || tok.Access != "A2" || form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "R1" {
		t.Fatalf("%v %#v %v", err, tok, form)
	}
	done()
	a, done = tokenServer(t, 200, `{"access_token":"A3","refresh_token":"R2","expires_in":3600}`, &form)
	if tok, _ = a.Refresh(context.Background(), "R1"); tok.Refresh != "R2" {
		t.Fatalf("rotated token = %#v", tok)
	}
	done()
	a, done = tokenServer(t, 400, `{"error":"invalid_grant"}`, &form)
	defer done()
	if _, err = a.Refresh(context.Background(), "R1"); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("err = %v", err)
	}
}

// Since November 2024 Spotify refuses new apps lists it makes, such as Daily Mix:
// reading one says so, while a refused play keeps its own error.
func TestARefusedListSaysWhy(t *testing.T) {
	for _, code := range []int{403, 404} {
		f := &fake{t: t, reply: func(*http.Request) (int, string) { return code, `{"error":{"status":404}}` }}
		c, done := f.client()
		if _, err := c.Browse(context.Background(), "playlist", []string{"spotify:playlist:37i9dQZF1E", ""}); !errors.Is(err, ErrRefused) {
			t.Errorf("%d on a list: %v", code, err)
		}
		if err := c.Play(context.Background(), "spotify:playlist:37i9dQZF1E", 0); errors.Is(err, ErrRefused) {
			t.Errorf("%d on play: %v", code, err)
		}
		if _, err := c.Browse(context.Background(), "liked", nil); errors.Is(err, ErrRefused) {
			t.Errorf("%d on Liked Songs blames Spotify's lists: %v", code, err)
		}
		done()
	}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/js-surya/q2-snapify/internal/q2spot"
)

const testClient = "0123456789abcdef0123456789abcdef"

// webFixture is a webBrowser on a fake Spotify: token answers the token endpoint, api the rest.
func webFixture(t *testing.T, token func(url.Values) (int, string), api func(*http.Request) string) (*webBrowser, *settings, *fakeVault) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			r.ParseForm()
			code, body := token(r.PostForm)
			w.WriteHeader(code)
			io.WriteString(w, body)
			return
		}
		io.WriteString(w, api(r))
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { webOn.Store(false) })
	s, v := &settings{}, &fakeVault{}
	store := v.store(t.TempDir())
	store.key, store.plain = "spotify_refresh", store.plain+"-spotify"
	w := newWebBrowser(server.Client(), store, func() (settings, error) { return *s, nil },
		func(change func(*settings)) error { change(s); return nil })
	w.client.API, w.auth.TokenURL = server.URL, server.URL+"/token"
	return w, s, v
}

func TestWebSignInKeepsTheEncoreTokenAndSignOutTakesOnlyItsOwn(t *testing.T) {
	w, s, v := webFixture(t, func(f url.Values) (int, string) {
		if f.Get("code") != "c0de" || f.Get("client_id") != testClient {
			t.Errorf("form = %v", f)
		}
		return 200, `{"access_token":"A","refresh_token":"R","expires_in":3600}`
	}, nil)
	v.secret = []byte(`{"encore_token":"E"}`)
	if err := w.signIn(context.Background(), testClient, "c0de", "ver"); err != nil {
		t.Fatal(err)
	}
	if got, sealed, _ := w.tokens.read(); got != "R" || !sealed || v.token(t) != "E" || !webOn.Load() || !s.webSignedIn() {
		t.Fatalf("token %q sealed %v, Encore's %q, settings %+v", got, sealed, v.token(t), s)
	}
	if err := w.signOut(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.tokens.read(); err == nil || v.token(t) != "E" || webOn.Load() || s.webSignedIn() || s.SpotifyClient != testClient {
		t.Fatalf("after signing out: %s, settings %+v", v.secret, s)
	}
}

func TestWebTokenIsReusedAndARotatedOneIsKept(t *testing.T) {
	n := 0
	w, s, _ := webFixture(t, func(f url.Values) (int, string) {
		n++
		return 200, fmt.Sprintf(`{"access_token":"A%d","refresh_token":"R%d","expires_in":3600}`, n, n)
	}, nil)
	s.SpotifyClient, s.SpotifySince = testClient, time.Now().Unix()
	w.tokens.save("R0")
	for range 2 {
		if got, err := w.token(context.Background(), false); got != "A1" || err != nil {
			t.Fatalf("%q %v", got, err)
		}
	}
	if got, _, _ := w.tokens.read(); got != "R1" {
		t.Fatalf("kept %q", got)
	}
	if got, _ := w.token(context.Background(), true); got != "A2" {
		t.Fatalf("a refused token was used again: %q", got)
	}
}

func TestEndedWebSignInAsksAgain(t *testing.T) {
	w, s, _ := webFixture(t, func(url.Values) (int, string) { return 400, `{"error":"invalid_grant"}` }, nil)
	s.SpotifyClient, s.SpotifySince = testClient, 1
	w.tokens.save("R0")
	webOn.Store(true)
	r := w.browse(context.Background(), "liked", nil)
	if r.Status != "error" || r.Message != "Sign in to Spotify again" || webOn.Load() || s.webSignedIn() {
		t.Fatalf("%#v, settings %+v", r, s)
	}
	if rows := w.webRows(context.Background(), *s, false).Rows; rows[0].URI != "web-phone" || rows[0].Title != "Sign in again" {
		t.Fatalf("rows = %#v", rows)
	}
}

func signedIn(t *testing.T, api func(*http.Request) string) *webBrowser {
	w, s, _ := webFixture(t, func(url.Values) (int, string) { return 200, `{"access_token":"A","expires_in":3600}` }, api)
	s.SpotifyClient, s.SpotifySince = testClient, time.Now().Unix()
	w.tokens.save("R")
	webOn.Store(true)
	return w
}

func TestMixedSearchPage(t *testing.T) {
	w := signedIn(t, func(*http.Request) string {
		return `{"tracks":{"total":20,"items":[{"uri":"spotify:track:t","name":"Hello","artists":[{"name":"Adele"}]}]},
			"artists":{"total":1,"items":[{"uri":"spotify:artist:a","name":"Adele"}]}}`
	})
	browse := func(op string, a []string) q2spot.Reply { return w.browse(context.Background(), op, a) }
	r := routeWeb("search", []string{"adele"}, nil, browse, true)
	want := []q2spot.Row{
		{Kind: "info", Title: "Artists"},
		{Kind: "list", URI: "artist", Context: "spotify:artist:a", Title: "Adele"},
		{Kind: "info", Title: "Tracks"},
		{Kind: "action", URI: "play", Context: "spotify:track:t", Position: "enqueue", Title: "Hello", Subtitle: "Adele"},
		{Kind: "list", URI: "search", Context: "tracks\tadele", Title: "More tracks…"},
	}
	if !reflect.DeepEqual(r.Rows, want) {
		t.Fatalf("rows = %#v", r.Rows)
	}
}

func TestSearchPagesDropRepeatsButNotTheirOwn(t *testing.T) {
	w := signedIn(t, func(r *http.Request) string {
		if r.URL.Query().Get("offset") == "0" {
			return `{"tracks":{"items":[{"uri":"spotify:track:a"},{"uri":"spotify:track:b"}]}}`
		}
		return `{"tracks":{"items":[{"uri":"spotify:track:b"},{"uri":"spotify:track:c"}]}}`
	})
	browse := func(a ...string) q2spot.Reply {
		return routeWeb("search", a, nil, func(op string, a []string) q2spot.Reply { return w.browse(context.Background(), op, a) }, true)
	}
	if r := browse("tracks\tx"); len(r.Rows) != 2 {
		t.Fatalf("first page = %#v", r.Rows)
	}
	for range 2 { // the page asked again is the same
		if r := browse("tracks\tx", "10"); len(r.Rows) != 1 || r.Rows[0].Context != "spotify:track:c" {
			t.Fatalf("second page = %#v", r.Rows)
		}
	}
}

func TestWebMenuSendsAccountToItsOwnPage(t *testing.T) {
	asked := ""
	routeWeb("account", nil, func(op string, _ []string) q2spot.Reply { asked = op; return reply() }, nil, true)
	if asked != "web-setup" {
		t.Fatalf("asked %q", asked)
	}
}

// commands is a fake Encore: the commands it got, in order, once n have come or a while has passed.
func encoreCommands(t *testing.T, e *encoreClient, n int, start func()) []string {
	got := make(chan string, 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, b, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var m struct {
				Command, URI string
				Enabled      *bool
			}
			json.Unmarshal(b, &m)
			if m.Enabled != nil {
				m.URI = fmt.Sprint(*m.Enabled)
			}
			got <- strings.TrimSpace(m.Command + " " + m.URI)
		}
	}))
	defer server.Close()
	conn, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	e.mu.Lock()
	e.conn, e.active = conn, true
	e.mu.Unlock()
	start()
	var list []string
	for len(list) < n {
		select {
		case c := <-got:
			list = append(list, c)
		case <-time.After(2 * time.Second):
			return list
		}
	}
	select {
	case c := <-got:
		list = append(list, c)
	case <-time.After(100 * time.Millisecond):
	}
	return list
}

func TestWebPlay(t *testing.T) {
	var asked []string
	refuse := false
	w := signedIn(t, func(r *http.Request) string {
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			asked = append(asked, r.URL.Path+" "+string(b))
			if refuse {
				panic(http.ErrAbortHandler)
			}
			return ""
		}
		return `{"total":9,"items":[{"track":{"uri":"spotify:track:a"}},{"track":{"uri":"spotify:track:b"}}]}`
	})
	e := &encoreClient{web: w}
	play := func(n int, args ...string) []string {
		asked = nil
		return encoreCommands(t, e, n, func() {
			if r := e.browse(context.Background(), "play", args); r.Status != "ok" {
				t.Errorf("%v: %#v", args, r)
			}
		})
	}
	check := func(name string, got, want []string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	check("list from its start", play(1, "spotify:playlist:p", "0", "spotify:track:a"), []string{"play spotify:playlist:p"})
	check("asked Spotify", asked, nil)
	check("a search result", play(1, "spotify:track:a"), []string{"play spotify:track:a"})
	check("mid-list", play(0, "spotify:playlist:p", "4", "spotify:track:a"), nil)
	check("asked Spotify", asked, []string{`/me/player/play {"context_uri":"spotify:playlist:p","offset":{"position":4}}`})
	check("Liked Songs", play(0, "spotify:collection", "7", "spotify:track:a"), nil)
	check("asked Spotify", asked, []string{`/me/player/play {"offset":{"position":0},"uris":["spotify:track:a","spotify:track:b"]}`})
	e.mu.Lock()
	e.shuffle = true
	e.mu.Unlock()
	check("list shuffled", play(0, "spotify:playlist:p", "0", "spotify:track:a"), nil)
	check("asked Spotify", asked, []string{`/me/player/play {"context_uri":"spotify:playlist:p","offset":{"position":0}}`})
	refuse = true
	check("Spotify can't", play(1, "spotify:playlist:p", "4", "spotify:track:a"), []string{"play spotify:track:a"})
}

// Spotify plays on the account's active speaker: Encore must be it first, not a phone.
func TestWebPlayMakesEncoreTheActiveSpeaker(t *testing.T) {
	e := &encoreClient{}
	asked := false
	e.web = signedIn(t, func(r *http.Request) string {
		e.mu.Lock()
		asked = asked || r.Method == http.MethodPut && e.active
		e.mu.Unlock()
		return ""
	})
	got := encoreCommands(t, e, 1, func() {
		e.mu.Lock()
		e.active = false
		e.mu.Unlock()
		time.AfterFunc(100*time.Millisecond, func() { on := true; e.apply(soloEvent{IsActive: &on}, time.Now()) })
		e.browse(context.Background(), "play", []string{"spotify:album:x", "3", "spotify:track:a"})
	})
	if !reflect.DeepEqual(got, []string{"activate"}) || !asked {
		t.Fatalf("commands %v, asked once active: %v", got, asked)
	}
}

func TestLaterPagesKeepTheirPositions(t *testing.T) {
	w := signedIn(t, func(*http.Request) string {
		return `{"total":99,"items":[{"item":{"uri":"spotify:track:n1"},"track":{"uri":"spotify:track:n1"}}]}`
	})
	if row := w.browse(context.Background(), "playlist", []string{"spotify:playlist:p", "50"}).Rows[0]; row.Position != "50" {
		t.Fatalf("row = %#v", row)
	}
}

// Another client ID, saved but not signed in with, must not end a working sign-in.
func TestNewClientIDWaitsForItsSignIn(t *testing.T) {
	w, s, _ := webFixture(t, nil, nil)
	s.SpotifyClient, s.SpotifySince = testClient, 1
	newWebSession(webHost, "1", testClient, w, nil).saveClient(strings.Repeat("f", 32))
	if s.SpotifyClient != testClient {
		t.Fatal("the signed-in client ID was replaced")
	}
	s.SpotifySince = 0
	newWebSession(webHost, "1", "", w, nil).saveClient(strings.Repeat("f", 32))
	if s.SpotifyClient == testClient {
		t.Fatal("a client ID isn't remembered before the first sign-in")
	}
}

func TestMenuWarnsBeforeTheSignInEnds(t *testing.T) {
	defer webUntil.Store(0)
	browse := func(string, []string) q2spot.Reply { return reply() }
	first := func() q2spot.Row { return routeWeb("menu", nil, nil, browse, true).Rows[0] }
	webUntil.Store(time.Now().Add(webWarn + time.Hour).Unix())
	if r := first(); r.URI == "web-setup" {
		t.Fatalf("warned too early: %#v", r)
	}
	webUntil.Store(time.Now().Add(webWarn - time.Hour).Unix())
	if r := first(); r.URI != "web-setup" || r.Title != "Sign in to Spotify again soon" {
		t.Fatalf("first row = %#v", r)
	}
}

// Spotify may bring back an older shuffle setting with a new list; the user's stays.
func TestWebPlayKeepsShuffle(t *testing.T) {
	for _, want := range []bool{true, false} {
		e := &encoreClient{shuffle: want}
		flip := func(on bool) {
			var ev soloEvent
			json.Unmarshal([]byte(fmt.Sprintf(`{"options":{"shuffle":%v}}`, on)), &ev)
			e.apply(ev, time.Now())
		}
		e.web = signedIn(t, func(*http.Request) string {
			time.AfterFunc(100*time.Millisecond, func() { flip(!want) })
			return ""
		})
		got := encoreCommands(t, e, 1, func() {
			e.browse(context.Background(), "play", []string{"spotify:album:x", "3", "spotify:track:a"})
		})
		if !reflect.DeepEqual(got, []string{fmt.Sprintf("set_shuffle %v", want)}) {
			t.Errorf("shuffle %v: %v", want, got)
		}
	}
}

func TestPressingShuffleRightAfterAPlayWins(t *testing.T) {
	e := &encoreClient{web: signedIn(t, func(*http.Request) string { return "" })}
	got := encoreCommands(t, e, 2, func() {
		e.browse(context.Background(), "play", []string{"spotify:album:x", "3", "spotify:track:a"})
		e.browse(context.Background(), "shuffle", []string{"on"})
		var ev soloEvent
		json.Unmarshal([]byte(`{"options":{"shuffle":true}}`), &ev)
		e.apply(ev, time.Now())
	})
	if !reflect.DeepEqual(got, []string{"set_shuffle true"}) {
		t.Fatalf("commands = %v", got)
	}
}

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

const webHost = "192.168.10.2:8888"

type webTry struct {
	t     *testing.T
	s     *webSession
	codes []string
	saved string
	ended int
}

func newWebTry(t *testing.T, client string) *webTry {
	w, _, _ := webFixture(t, nil, nil)
	x := &webTry{t: t}
	x.s = newWebSession(webHost, "123456", client, w, func() { x.ended++ })
	x.s.signIn = func(_ context.Context, client, code, verifier string) error {
		x.codes = append(x.codes, client+" "+code)
		return nil
	}
	x.s.saveClient = func(id string) error { x.saved = id; return nil }
	return x
}

func (x *webTry) do(method, path string, form url.Values, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+webHost+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	x.s.ServeHTTP(w, r)
	return w
}

func TestWebSetupFromClientIDToSignedIn(t *testing.T) {
	x := newWebTry(t, "")
	if w := x.do("GET", "/spotify/123456", nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), webRedirect) || !strings.Contains(w.Body.String(), "Client ID") {
		t.Fatalf("first page: %d", w.Code)
	}
	if body := x.do("GET", "/spotify/123456?step=2", nil, "").Body.String(); !strings.Contains(body, `name="client"`) || strings.Contains(body, webRedirect) {
		t.Fatal("step 2 is the client ID alone")
	}
	if w := x.do("POST", "/spotify/123456", url.Values{"client": {"nope"}}, "http://"+webHost); w.Code != 400 || x.saved != "" {
		t.Fatalf("a bad client ID was taken: %d", w.Code)
	}
	if w := x.do("POST", "/spotify/123456", url.Values{"client": {" " + strings.ToUpper(testClient) + "\n"}}, "http://"+webHost); w.Code != 303 || x.saved != testClient {
		t.Fatalf("client ID: %d, saved %q", w.Code, x.saved)
	}
	body := x.do("GET", "/spotify/123456", nil, "").Body.String()
	if !strings.Contains(body, "https://accounts.spotify.com/authorize?") || strings.Contains(body, x.s.verifier) {
		t.Fatal("the sign-in page needs Spotify's link, and never the verifier")
	}
	if w := x.do("GET", "/callback?code=abc&state="+url.QueryEscape(x.s.state), nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "signed in") {
		t.Fatalf("callback: %d", w.Code)
	}
	x.do("GET", "/callback?code=abc&state="+url.QueryEscape(x.s.state), nil, "") // tapped twice
	if len(x.codes) != 1 || x.codes[0] != testClient+" abc" || x.ended != 1 {
		t.Fatalf("codes %v, ended %d", x.codes, x.ended)
	}
}

func TestWebSetupRefusesWhatIsNotItsOwn(t *testing.T) {
	x := newWebTry(t, testClient)
	if strings.Contains(x.s.state, x.s.pin) || !strings.HasSuffix(x.s.state, "."+webHost) {
		t.Fatalf("state = %q", x.s.state)
	}
	if w := x.do("GET", "/callback?code=abc&state=wrong", nil, ""); w.Code != 403 || x.s.wrong != 0 {
		t.Fatalf("another sign-in's answer: %d", w.Code)
	}
	if w := x.do("POST", "/spotify/123456", url.Values{"pasted": {strings.Repeat("c", 40)}}, "https://elsewhere.example"); w.Code != 403 {
		t.Fatalf("cross-origin: %d", w.Code)
	}
	for range maxWrongPINs {
		x.do("GET", "/spotify/000000", nil, "")
	}
	if w := x.do("GET", "/spotify/123456", nil, ""); w.Code != 404 || x.ended != 1 || len(x.codes) != 0 {
		t.Fatalf("after wrong PINs: %d, ended %d, codes %v", w.Code, x.ended, x.codes)
	}
}

func TestPastedCode(t *testing.T) {
	const state = "abc.192.168.1.2:8888"
	code := strings.Repeat("Q", 40)
	for _, c := range []struct{ in, want string }{
		{webRedirect + "?code=" + code + "&state=" + url.QueryEscape(state), code},
		{" " + code + "\n", code},
		{webRedirect + "?code=" + code + "&state=other", ""},
		{webRedirect + "?error=access_denied&state=" + state, ""},
		{webRedirect, ""},
		{"hello", ""},
	} {
		if got, err := pastedCode(c.in, state); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%q: %q, %v", c.in, got, err)
		}
	}
}

func TestEncoreScriptStillPostsToTheSetupPath(t *testing.T) {
	x := newWebTry(t, testClient)
	if w := x.do("POST", "/setup/123456", nil, ""); w.Code != http.StatusNotFound || x.s.wrong != 0 {
		t.Fatalf("%d: the Encore form has a session of its own", w.Code)
	}
}

// Spotify's "no" lands on /callback; pasting a code from there must still work.
func TestWebSetupRecoversFromARefusedSignIn(t *testing.T) {
	x := newWebTry(t, testClient)
	w := x.do("GET", "/callback?error=access_denied&state="+url.QueryEscape(x.s.state), nil, "")
	if w.Code != 303 || w.Header().Get("Location") != "/spotify/123456" {
		t.Fatalf("%d to %q", w.Code, w.Header().Get("Location"))
	}
	if body := x.do("GET", "/spotify/123456", nil, "").Body.String(); !strings.Contains(body, "sign you in. Tap Sign in") {
		t.Fatal("the page doesn't say what happened")
	}
	if body := x.do("GET", "/spotify/123456", nil, "").Body.String(); strings.Contains(body, "sign you in. Tap Sign in") {
		t.Fatal("the message stays after a reload")
	}
	w = x.do("POST", "/spotify/123456", url.Values{"pasted": {strings.Repeat("c", 40)}}, "http://"+webHost)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "signed in") || len(x.codes) != 1 {
		t.Fatalf("pasting afterwards: %d, codes %v", w.Code, x.codes)
	}
}

// The Q2 shows an address and a PIN to type when a phone can't scan.
func TestTypedAddressAsksForThePIN(t *testing.T) {
	x := newWebTry(t, testClient)
	if w := x.do("GET", "/", nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `name="pin"`) {
		t.Fatalf("typed address: %d", w.Code)
	}
	if w := x.do("GET", "/?pin=123+456", nil, ""); w.Code != 303 || w.Header().Get("Location") != "/spotify/123456" {
		t.Fatalf("right PIN: %d to %q", w.Code, w.Header().Get("Location"))
	}
	for range maxWrongPINs {
		if w := x.do("GET", "/?pin=000000", nil, ""); w.Code == 303 {
			t.Fatal("a wrong PIN was let in")
		}
	}
	if w := x.do("GET", "/?pin=123456", nil, ""); w.Code != 404 || x.ended != 1 {
		t.Fatalf("after wrong PINs: %d, ended %d", w.Code, x.ended)
	}
}

// The guide names the setup pages' buttons: it must change when they do.
func TestGuideNamesThePagesButtons(t *testing.T) {
	guide, err := os.ReadFile("docs/own-spotify-app.md")
	if err != nil {
		t.Fatal(err)
	}
	var pages string
	for _, f := range []string{"webpages.go", "relay/callback.html"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		pages += string(b)
	}
	for _, label := range []string{"Open Spotify's site", "Copy", "I've made it", "Client ID", "Next", "Sign in",
		"Didn't come back here?", "Use another Spotify app", "Continue to your Q2", "You're signed in", "Leave it empty"} {
		if !strings.Contains(pages, label) {
			t.Errorf("the pages no longer say %q", label)
		}
		if !strings.Contains(string(guide), label) {
			t.Errorf("the guide doesn't say %q", label)
		}
	}
}

// The guide's Q2 menu paths must name rows the Q2 shows.
func TestGuideNamesTheQ2Menus(t *testing.T) {
	guide, err := os.ReadFile("docs/own-spotify-app.md")
	if err != nil {
		t.Fatal(err)
	}
	var code string
	for _, f := range []string{"settingsmenu.go", "webbrowse.go", "cardapp.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		code += string(b)
	}
	for _, label := range []string{"Settings", "Account", "Sign in from your phone", "Scan to sign in to Spotify", "Sign in again", "Sign out"} {
		if !strings.Contains(code, `"`+label+`"`) {
			t.Errorf("the Q2 no longer shows %q", label)
		}
		if !strings.Contains(string(guide), "**"+label) && !strings.Contains(string(guide), "→ "+label) {
			t.Errorf("the guide doesn't name %q", label)
		}
	}
}

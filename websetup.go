package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/spotweb"
)

// webRedirect is the return address users enter in their own Spotify app. It is permanent: moving
// it breaks every sign-in. The page there (relay/callback.html) only sends the browser on to the
// Q2; without it, the address it lands on can be pasted into the setup page instead.
const webRedirect = "https://js-surya.github.io/q2-snapify/callback"

// webSession is one phone sign-in: the setup page behind the PIN, and /callback, where Spotify's
// answer arrives, behind a state of its own. Spotify and the return page see the state, so it
// carries only a random value and the Q2's address, never the PIN.
type webSession struct {
	host, pin       string
	state, verifier string
	auth            func(client string) spotweb.Auth
	signIn          func(ctx context.Context, client, code, verifier string) error
	saveClient      func(string) error
	completed       func()

	mu     sync.Mutex
	client string
	notice string // what went wrong at /callback, for the setup page's next showing
	wrong  int
	done   bool
}

func newWebSession(host, pin, client string, w *webBrowser, completed func()) *webSession {
	return &webSession{host: host, pin: pin, client: client, state: webState(host), verifier: spotweb.NewVerifier(),
		auth: w.authFor, signIn: w.signIn, completed: completed,
		saveClient: func(id string) error {
			return w.update(func(s *settings) {
				if s.SpotifySince == 0 { // else signIn replaces it, once it works
					s.SpotifyClient = id
				}
			})
		}}
}

func webState(host string) string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:]) + "." + host
}

func validClientID(s string) bool {
	if len(s) != 32 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// pastedCode is the code in what the user pasted: the whole address they landed on, whose state must
// be this session's, or the code alone.
func pastedCode(pasted, state string) (string, error) {
	pasted = strings.TrimSpace(pasted)
	if !strings.Contains(pasted, "?") {
		if len(pasted) < 20 || len(pasted) > 2048 || strings.ContainsAny(pasted, " /:&=") {
			return "", errors.New("That isn't the address Spotify sent you to. Copy all of it, from https to the end.")
		}
		return pasted, nil
	}
	u, err := url.Parse(pasted)
	if err != nil || u.Query().Get("code") == "" {
		return "", errors.New("There is no sign-in code in that address. Tap Sign in again, then copy the whole address.")
	}
	if subtle.ConstantTimeCompare([]byte(u.Query().Get("state")), []byte(state)) != 1 {
		return "", errors.New("That address is from another sign-in. Tap Sign in again.")
	}
	return u.Query().Get("code"), nil
}

type webPage struct {
	Step                                  int // 1 make the app, 2 its client ID, 3 sign in, 4 done
	Nonce, Redirect, SignIn, Error, Until string
}

// page shows step, or where the session has got to if that is further on.
func (s *webSession) page(w http.ResponseWriter, code, step int, problem string) {
	p := webPage{Step: step, Nonce: newNonce(), Redirect: webRedirect, Error: problem}
	switch {
	case s.done:
		p.Step, p.Until = 4, time.Now().Add(webSignIn).Format("2 January 2006")
	case s.client != "":
		p.Step, p.SignIn = 3, s.auth(s.client).AuthorizeURL(s.state, s.verifier)
	}
	writePage(w, code, webSetupPage, p.Nonce, p)
}

// problem shows the setup page with what went wrong, at its own address: its form and links don't
// work from /callback.
func (s *webSession) problem(w http.ResponseWriter, r *http.Request, text string) {
	s.notice = text
	http.Redirect(w, r, "/spotify/"+s.pin, http.StatusSeeOther)
}

func pinPage(w http.ResponseWriter, problem string) {
	writePage(w, http.StatusOK, webPINPage, "", problem)
}

func (s *webSession) finish(w http.ResponseWriter, r *http.Request, code string) {
	if err := s.signIn(r.Context(), s.client, code, s.verifier); err != nil {
		s.problem(w, r, err.Error())
		return
	}
	s.done = true
	s.page(w, http.StatusOK, 1, "")
	if s.completed != nil {
		s.completed()
	}
}

func (s *webSession) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin") // the PIN is in the address: Spotify must not see it
	w.Header().Set("X-Content-Type-Options", "nosniff")
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Host != s.host {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/callback" && r.Method == http.MethodGet {
		q := r.URL.Query()
		switch {
		case s.done:
			s.page(w, http.StatusOK, 1, "") // the return page's link, tapped after it went on by itself
		case s.client == "" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(s.state)) != 1:
			http.Error(w, "This sign-in has ended. Start again on your Q2.", http.StatusForbidden)
		case q.Get("code") == "":
			s.problem(w, r, "Spotify didn't sign you in. Tap Sign in to try again.")
		default:
			s.finish(w, r, q.Get("code"))
		}
		return
	}
	pin, ok := strings.CutPrefix(r.URL.Path, "/spotify/")
	typed := r.URL.Path == "/" && r.Method == http.MethodGet
	if typed { // the address as the Q2 shows it, typed instead of scanned
		pin, ok = strings.ReplaceAll(r.URL.Query().Get("pin"), " ", ""), true
	}
	if !ok || s.wrong >= maxWrongPINs {
		http.NotFound(w, r)
		return
	}
	if typed && pin == "" {
		pinPage(w, "")
		return
	}
	if subtle.ConstantTimeCompare([]byte(pin), []byte(s.pin)) != 1 {
		if s.wrong++; s.wrong == maxWrongPINs && s.completed != nil {
			s.completed()
		}
		if typed {
			pinPage(w, "That isn't the PIN on your Q2.")
			return
		}
		http.NotFound(w, r)
		return
	}
	if typed {
		http.Redirect(w, r, "/spotify/"+s.pin, http.StatusSeeOther)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.host {
		http.Error(w, "Open the setup link shown on the Q2.", http.StatusForbidden)
		return
	}
	switch {
	case r.Method == http.MethodGet:
		if r.URL.Query().Has("change") && !s.done {
			s.client = ""
		}
		step, notice := 1, s.notice
		if r.URL.Query().Get("step") == "2" {
			step = 2
		}
		s.notice = ""
		s.page(w, http.StatusOK, step, notice)
		return
	case r.Method != http.MethodPost:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	case s.done:
		s.page(w, http.StatusOK, 1, "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil {
		s.page(w, http.StatusBadRequest, 2, "That didn't arrive in one piece. Try again.")
		return
	}
	if r.PostForm.Has("client") {
		id := strings.ToLower(strings.TrimSpace(r.PostForm.Get("client")))
		if !validClientID(id) {
			s.page(w, http.StatusBadRequest, 2, "A Client ID is 32 letters and digits. Copy it from your app's page on Spotify's site.")
			return
		}
		if err := s.saveClient(id); err != nil {
			s.page(w, http.StatusServiceUnavailable, 2, "Could not save it on the Q2. Try again.")
			return
		}
		s.client = id
		http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
		return
	}
	code, err := pastedCode(r.PostForm.Get("pasted"), s.state)
	if s.client == "" || err != nil {
		problem := "Enter your Client ID first."
		if err != nil {
			problem = err.Error()
		}
		s.page(w, http.StatusBadRequest, 2, problem)
		return
	}
	s.finish(w, r, code)
}

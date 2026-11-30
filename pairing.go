package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/qr"
)

const pairingPort = "8888"
const pairStateFile = "/tmp/q2-snapify.state"

type spotifyPairing struct {
	client *spotifyClient
	mu     sync.Mutex
	server *http.Server
	done   func()
}

func clientID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, ch := range s {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F') {
			return false
		}
	}
	return true
}

func redirectURL(s string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	const problem = "Use an HTTPS address ending in /callback"
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "/callback" ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New(problem)
	}
	if u.Scheme == "https" {
		return u, nil
	}
	if u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() == pairingPort {
		return u, nil
	}
	return nil, errors.New(problem)
}

func randomString() string {
	b := make([]byte, 32)
	// On supported Go versions crypto/rand.Read always fills this slice or terminates.
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (p *spotifyPairing) active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.server != nil
}

func (p *spotifyPairing) stop() {
	p.mu.Lock()
	stop := p.done
	p.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (p *spotifyPairing) start(ctx context.Context, s settings) error {
	if !clientID(s.SpotifyID) {
		return errors.New("Enter your Spotify app client ID first")
	}
	u, err := redirectURL(s.SpotifyRedirect)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil {
		return nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+pairingPort)
	if err != nil {
		return errors.New("Spotify sign-in port is already in use")
	}
	oneTimePath := "/pair/" + randomString()
	state, verifier := randomString(), randomString()
	hash := sha256.Sum256([]byte(verifier))
	params := url.Values{
		"client_id": {s.SpotifyID}, "response_type": {"code"}, "redirect_uri": {u.String()},
		"scope": {spotifyScopes}, "state": {state},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
	}
	browser := u.Scheme + "://" + u.Host + oneTimePath
	code, err := qr.Encode([]byte(browser))
	if err != nil {
		listener.Close()
		return err
	}
	if err = atomicWrite(pairStateFile, []byte(fmt.Sprintf("addr=%s\nqrsize=%d\nqr=%s\nnote=Authorize Spotify\n", u.Host, code.Size, code.Hex()))); err != nil {
		listener.Close()
		return err
	}
	mux := http.NewServeMux()
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 4 * time.Second, WriteTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	p.server = server
	pairCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.server != server {
				return
			}
			os.Remove(pairStateFile)
			server.Close()
			p.server = nil
			p.done = nil
		})
	}
	p.done = stop
	var callback sync.Once
	mux.HandleFunc("GET "+oneTimePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, p.client.accountsURL+"/authorize?"+params.Encode(), http.StatusSeeOther)
	})
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 || q.Get("code") == "" || len(q.Get("code")) > 1024 {
			http.Error(w, "Spotify authorization was declined or the sign-in session did not match.", http.StatusBadRequest)
			return
		}
		used := false
		callback.Do(func() {
			used = true
			err := p.client.authorize(pairCtx, s.SpotifyID, u.String(), q.Get("code"), verifier)
			if err != nil {
				http.Error(w, err.Error()+". Start a new sign-in on the Q2.", http.StatusBadGateway)
			} else {
				fmt.Fprintln(w, "Spotify connected. Return to Snapify on your Q2.")
			}
			time.AfterFunc(300*time.Millisecond, stop)
		})
		if !used {
			http.Error(w, "This sign-in link has been used.", http.StatusGone)
		}
	})
	go func() { <-pairCtx.Done(); stop() }()
	go func() { server.Serve(listener); stop() }()
	return nil
}

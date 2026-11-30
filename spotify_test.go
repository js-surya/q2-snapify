package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/js-surya/q2-snapify/internal/vault"
)

func TestSpotifyBrowseAndPlay(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	var saved []byte
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("code_verifier") != "verifier" {
				t.Error("missing PKCE verifier")
			}
			w.Write([]byte(`{"access_token":"access","refresh_token":"refresh","expires_in":3600}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer access" {
			t.Error("missing access token")
		}
		switch r.URL.Path {
		case "/search":
			if r.URL.Query().Get("q") != "Husn" {
				t.Error("missing search term")
			}
			w.Write([]byte(`{"tracks":{"items":[{"id":"abc123","uri":"spotify:track:abc123","name":"Husn","artists":[{"name":"Anuv Jain"}]}]},"albums":{"items":[]},"playlists":{"items":[]}}`))
		case "/playlists/list123/items":
			w.Write([]byte(`{"items":[{"item":{"id":"abc123","uri":"spotify:track:abc123","name":"Husn"}}],"next":null}`))
		case "/me/player/play":
			if r.Method != "PUT" || r.URL.Query().Get("device_id") != "chosenDevice" {
				t.Error("wrong playback target")
			}
			var b struct {
				Context string `json:"context_uri"`
				Offset  struct{ Position int }
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || b.Context != "spotify:playlist:list123" || b.Offset.Position != 20 {
				t.Error("playlist context or offset lost")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected API path")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &spotifyClient{http: server.Client(), apiURL: server.URL, accountsURL: server.URL,
		read: func() ([]byte, error) {
			if saved == nil {
				return nil, vault.ErrNone
			}
			return saved, nil
		},
		write:  func(b []byte) error { saved = append([]byte(nil), b...); return nil },
		remove: func() error { saved = nil; return nil }}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.authorize(ctx, id, "http://127.0.0.1:8888/callback", "authorized", "verifier"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "refresh") {
		t.Fatal("token did not reach Vault")
	}
	s := settings{SpotifyID: id, SpotifyDevice: "chosenDevice"}
	search, _ := spotifyPageReply(ctx, client, nil, s, "search", []string{"Husn"}, nil)
	if len(search.Rows) != 2 || search.Rows[1].Title != "Husn" || search.Rows[1].Subtitle != "Anuv Jain" {
		t.Fatalf("wrong search: %+v", search)
	}
	playlist, _ := spotifyPageReply(ctx, client, nil, s, "sp-playlist", []string{"list123", "20"}, nil)
	if len(playlist.Rows) != 3 || playlist.Rows[2].Context != "spotify:playlist:list123|20" {
		t.Fatalf("wrong playlist: %+v", playlist)
	}
	s.Server = "snapcast.example:1704"
	started := false
	play, _ := spotifyPageReply(ctx, client, nil, s, "sp-play", []string{playlist.Rows[2].Context}, func() error {
		started = true
		return nil
	})
	if play.Status != "ok" || !started {
		t.Fatalf("play failed: %+v", play)
	}
	if len(requested) != 4 {
		t.Fatalf("wanted four requests, got %v", requested)
	}
}

func TestSpotifyRedirect(t *testing.T) {
	for _, raw := range []string{"https://q2.example.test:8888/callback", "http://127.0.0.1:8888/callback"} {
		u, err := redirectURL(raw)
		if err != nil || u == nil || u.String() != raw {
			t.Fatalf("rejected callback %s", raw)
		}
	}
	for _, raw := range []string{"http://192.168.1.3:8888/callback", "https://q2.example.test/other", "https://q2.example.test/callback?code=x", "https://name@q2.example.test/callback", "http://localhost:8888/callback"} {
		if _, err := redirectURL(raw); err == nil {
			t.Fatalf("allowed invalid callback %s", raw)
		}
	}
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNativePlaylistContextAndCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/playlists/list123/items":
			if r.URL.Query().Get("offset") != "20" {
				t.Error("lost playlist cursor")
			}
			w.Write([]byte(`{"items":[{"item":{"id":"song123","uri":"spotify:track:song123","name":"Track","artists":[{"name":"Artist"}]}}],"next":"next"}`))
		case "/me/player/play":
			var body struct {
				Context string `json:"context_uri"`
				Offset  struct{ Position int }
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Context != "spotify:playlist:list123" || body.Offset.Position != 20 {
				t.Error("lost selected playlist position")
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &spotifyClient{http: srv.Client(), apiURL: srv.URL, token: spotifyToken{ClientID: "client", Access: "access", Refresh: "refresh", Expires: time.Now().Add(time.Hour)}}
	s := settings{SpotifyID: "client", SpotifyDevice: "device"}
	r := nativeAPI(context.Background(), c, s, "playlist", []string{"spotify:playlist:list123", "20"})
	if r.Status != "ok" || r.Cursor != "40" || len(r.Rows) != 1 || r.Rows[0].URI != "spotify:track:song123" || r.Rows[0].Context != "spotify:playlist:list123" || r.Rows[0].Position != "20" {
		t.Fatalf("wrong native playlist: %+v", r)
	}
	row := r.Rows[0]
	r = nativeAPI(context.Background(), c, s, "play", []string{row.Context, row.Position, row.URI})
	if r.Status != "ok" {
		t.Fatalf("native play failed: %+v", r)
	}
}

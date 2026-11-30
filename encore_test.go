package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestEncoreTrackAndPositionAnchor(t *testing.T) {
	var msg soloEvent
	raw := []byte(`{"type":"playback_state","status":"playing","item":{"uri":"spotify:track:song123","decorations":{"identity":{"name":"Title"},"parent":{"entity":{"decorations":{"identity":{"name":"Album"}}}},"creators":[{"entity":{"decorations":{"identity":{"name":"Artist"}}}}],"visual_identity":{"cover":[{"url":"https://i.scdn.co/image/test","size":"large"}]},"playback":{"duration_ms":180000}}},"position":{"position_ms":30000,"timestamp_ms":1000000,"speed":1}}`)
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatal(err)
	}
	e := new(encoreClient)
	now := time.UnixMilli(1001000)
	e.apply(msg, now)
	if !e.ready || e.item.Name != "Title" || e.item.artist() != "Artist" || e.item.Album.Name != "Album" || e.positionNow(now.Add(time.Second)) != 32000 {
		t.Fatalf("incorrect Encore state: %+v", e)
	}
	e.apply(soloEvent{Type: "playback_changed", Status: "paused"}, now.Add(time.Second))
	if e.playing || e.positionNow(now.Add(5*time.Second)) != 32000 {
		t.Fatal("paused position keeps advancing")
	}
	inactive := false
	e.apply(soloEvent{Type: "playback_state", Status: "playing", IsActive: &inactive}, now.Add(5*time.Second))
	if e.playing || e.speed != 0 {
		t.Fatal("inactive Soloist must not claim local audio is playing")
	}
}

func TestInactiveSoloistIsActivatedBeforePlay(t *testing.T) {
	commands := make(chan []string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		var got []string
		for range 2 {
			_, b, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var message struct {
				Command string `json:"command"`
			}
			if json.Unmarshal(b, &message) != nil {
				return
			}
			got = append(got, message.Command)
		}
		commands <- got
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	e := &encoreClient{conn: conn}
	if err := e.command(ctx, "play", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-commands:
		if len(got) != 2 || got[0] != "activate" || got[1] != "play" {
			t.Fatalf("incorrect Connect takeover: %v", got)
		}
	case <-ctx.Done():
		t.Fatal("activation/play commands were not delivered")
	}
}

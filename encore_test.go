package main

import (
	"encoding/json"
	"testing"
	"time"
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
}

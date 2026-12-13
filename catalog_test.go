package main

import "testing"

func TestCatalogStateUsesItsMonotonicAnchor(t *testing.T) {
	raw := []byte("state=playing\ntrack=track-id\ntitle=Title\nartist=Artist\nalbum=Album\nduration=10000\nposition=2000\nat=5000\ncover=1\n")
	v := catalogView(raw, 6500)
	if !v.Playing || v.Position != 3500 || v.Cover != catalogStatePath+".jpg" {
		t.Fatalf("local state did not preserve its timing/cover: %+v", v)
	}
	v = catalogView([]byte("state=paused\nduration=10000\nposition=2000\nat=5000\n"), 6500)
	if v.Playing || v.Position != 2000 {
		t.Fatal("paused local playback advanced")
	}
	v = catalogView(raw, 50000)
	if v.Position != v.Duration {
		t.Fatal("local position ran past the track end")
	}
}

func TestPlaybackOptionsRemainExplicitAndBounded(t *testing.T) {
	p := (playbackOptions{BufferMS: -1, OutputBits: 32, TrimDB: 12, SyncOffsetMS: 10000}).normalized()
	if p.BufferMS != 350 || p.OutputBits != 0 || p.TrimDB != 0 || p.SyncOffsetMS != 3000 {
		t.Fatal("invalid playback settings were not bounded", p)
	}
	p = (playbackOptions{BufferMS: 800, OutputBits: 16, TrimDB: -6}).normalized()
	if p.BufferMS != 800 || p.OutputBits != 16 || p.TrimDB != -6 {
		t.Fatal("valid explicit preferences were lost", p)
	}
}

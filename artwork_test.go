package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCoverKeepsOriginalAspectRatio(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 160, 80))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{190, 20, 100, 255}), image.Point{}, draw.Src)
	thumb := fitCover(src, 64)
	if thumb.RGBAAt(0, 0) == src.RGBAAt(0, 0) || thumb.RGBAAt(32, 32) != src.RGBAAt(0, 0) {
		t.Fatal("cover was cropped or stretched")
	}
	i := spotifyItem{Images: []spotifyImage{{URL: "https://i.scdn.co/image/small", Width: 64}, {URL: "https://i.scdn.co/image/large", Width: 300}}}
	if i.cover(64) != i.Images[0].URL || i.cover(192) != i.Images[1].URL {
		t.Fatal("wrong image resolution selected")
	}
}

type artTransport func(*http.Request) (*http.Response, error)

func (f artTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestArtworkDiskCacheReusesResizedAlbumAcrossInstances(t *testing.T) {
	var encoded bytes.Buffer
	jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 300, 300)), nil)
	calls := 0
	client := &http.Client{Transport: artTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(encoded.Bytes())), Header: make(http.Header)}, nil
	})}
	dir := t.TempDir()
	job := coverTask{file: "first", url: "https://i.scdn.co/image/shared-album", size: 64}
	for _, name := range []string{"first.jpg", "second.jpg"} {
		a := &artwork{http: client, cacheDir: filepath.Join(dir, "cache")}
		os.MkdirAll(a.cacheDir, 0700)
		if err := a.fetch(context.Background(), job, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("same album was downloaded %d times", calls)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "first.jpg"))
	b, _ := os.ReadFile(filepath.Join(dir, "second.jpg"))
	if !bytes.Equal(a, b) {
		t.Fatal("cached image changed on reuse")
	}
}

func TestArtworkCacheEvictsOldestUntilBothLimitsAreMet(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"old.jpg", "middle.jpg", "recent.jpg"} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, make([]byte, 200), 0600)
		when := time.Now().Add(time.Duration(i-3) * time.Minute)
		os.Chtimes(path, when, when)
	}
	pruneImageCache(dir, 450, 2)
	if _, err := os.Stat(filepath.Join(dir, "old.jpg")); !os.IsNotExist(err) {
		t.Fatal("least-recently-used image was retained")
	}
	if _, err := os.Stat(filepath.Join(dir, "recent.jpg")); err != nil {
		t.Fatal("recent image was evicted")
	}
}

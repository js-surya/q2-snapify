package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
	"golang.org/x/image/draw"
)

const artDir = "/tmp/q2-snapify.art"

type spotifyImage struct {
	URL   string
	Width int
}

func (i spotifyItem) cover(size int) string {
	images := i.Images
	if len(images) == 0 {
		images = i.Album.Images
	}
	var best spotifyImage
	rank := func(i spotifyImage) int {
		if i.Width <= 0 {
			return 3000
		}
		if i.Width < size {
			return 1000 + (size - i.Width)
		}
		return i.Width - size
	}
	for _, art := range images {
		if spotifyImageURL(art.URL) && (best.URL == "" || rank(art) < rank(best)) {
			best = art
		}
	}
	return best.URL
}

func spotifyImageURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "i.scdn.co" || host == "mosaic.scdn.co" || strings.HasSuffix(host, ".spotifycdn.com")
}

type coverTask struct {
	file, url string
	size      int
}

type coverRecord struct {
	url     string
	pending bool
	retry   time.Time
}

type artwork struct {
	http     *http.Client
	jobs     chan coverTask
	mu       sync.Mutex
	known    map[string]coverRecord
	cacheDir string
	pruned   time.Time
}

func newArtwork(ctx context.Context, http *http.Client) (*artwork, error) {
	if err := os.MkdirAll(artDir, 0755); err != nil {
		return nil, err
	}
	a := &artwork{http: http, jobs: make(chan coverTask, 32), known: map[string]coverRecord{}}
	if executable, err := os.Executable(); err == nil && filepath.Base(filepath.Dir(executable)) == ".snapify" {
		cache := filepath.Join(filepath.Dir(executable), "cache", "artwork")
		if os.MkdirAll(cache, 0700) == nil {
			a.cacheDir = cache
		}
	}
	go a.worker(ctx)
	return a, nil
}

func nativeCoverKey(row q2spot.Row) string {
	h := fnv.New32a()
	io.WriteString(h, row.URI+"\t"+row.Context)
	return fmt.Sprintf("%08x", h.Sum32())
}

func (a *artwork) thumbnail(row q2spot.Row, item spotifyItem) bool {
	if a == nil {
		return false
	}
	_, waiting := a.get(nativeCoverKey(row), item.cover(64), 64)
	return waiting
}

// get returns a ready image and whether a visible result may still arrive.
func (a *artwork) get(key, src string, size int) (string, bool) {
	if src == "" {
		return "", false
	}
	path := filepath.Join(artDir, key+".jpg")
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.known[key]
	if old.pending {
		return "", true
	}
	if old.url == src {
		if info, err := os.Stat(path); err == nil {
			if time.Since(info.ModTime()) > time.Minute {
				now := time.Now()
				os.Chtimes(path, now, now)
			}
			return path, false
		}
		if time.Now().Before(old.retry) {
			return "", false
		}
	} else {
		_ = os.Remove(path)
	}
	if len(a.known) > 192 {
		for k, e := range a.known {
			if !e.pending {
				delete(a.known, k)
			}
		}
	}
	select {
	case a.jobs <- coverTask{key, src, size}:
		a.known[key] = coverRecord{url: src, pending: true}
	default:
	}
	return "", true
}

func (a *artwork) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-a.jobs:
			path := filepath.Join(artDir, job.file+".jpg")
			err := a.fetch(ctx, job, path)
			a.mu.Lock()
			rec := coverRecord{url: job.url}
			if err != nil {
				rec.retry = time.Now().Add(time.Minute)
			}
			a.known[job.file] = rec
			a.mu.Unlock()
			if err == nil {
				pruneArtwork()
				if a.cacheDir != "" && time.Since(a.pruned) > time.Minute {
					pruneImageCache(a.cacheDir, 50<<20, 2000)
					a.pruned = time.Now()
				}
			}
		}
	}
}

func (a *artwork) fetch(ctx context.Context, job coverTask, path string) error {
	if !spotifyImageURL(job.url) {
		return fmt.Errorf("unsupported artwork URL")
	}
	cachePath := ""
	if a.cacheDir != "" {
		// One cache entry per image/size, so tracks on the same album reuse it.
		hash := sha256.Sum256([]byte(fmt.Sprintf("%d\t%s", job.size, job.url)))
		cachePath = filepath.Join(a.cacheDir, fmt.Sprintf("%x.jpg", hash[:]))
		if info, err := os.Stat(cachePath); err == nil && info.Size() > 0 && info.Size() <= 512<<10 {
			if data, err := os.ReadFile(cachePath); err == nil {
				if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width == job.size && cfg.Height == job.size {
					if time.Since(info.ModTime()) > time.Minute {
						now := time.Now()
						os.Chtimes(cachePath, now, now)
					}
					return atomicWrite(path, data)
				}
			}
			os.Remove(cachePath)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, job.url, nil)
	if err != nil {
		return err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("artwork unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 768<<10))
	if err != nil {
		return err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 1024 || cfg.Height > 1024 {
		return fmt.Errorf("invalid artwork")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	img := fitCover(src, job.size)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 88}); err != nil {
		return err
	}
	if cachePath != "" {
		_ = atomicWrite(cachePath, encoded.Bytes())
	}
	return atomicWrite(path, encoded.Bytes())
}

func fitCover(src image.Image, size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	box := src.Bounds()
	big := max(box.Dx(), box.Dy())
	w, h := max(1, box.Dx()*size/big), max(1, box.Dy()*size/big)
	dest := image.Rect((size-w)/2, (size-h)/2, (size-w)/2+w, (size-h)/2+h)
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{18, 23, 28, 255}), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(img, dest, src, src.Bounds(), draw.Src, nil)
	return img
}

func pruneArtwork() {
	pruneImageCache(artDir, 8<<20, 90)
}

func pruneImageCache(directory string, maxBytes int64, maxFiles int) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	var files []os.FileInfo
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jpg") {
			continue
		}
		if st, err := entry.Info(); err == nil {
			files = append(files, st)
			total += st.Size()
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	remaining := len(files)
	for _, f := range files {
		if total <= maxBytes && remaining <= maxFiles {
			break
		}
		if os.Remove(filepath.Join(directory, f.Name())) == nil {
			total -= f.Size()
			remaining--
		}
	}
}

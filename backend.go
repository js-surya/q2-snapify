package main

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

var (
	backendSelection  = "/mnt/mmc/.snapify/encore-enabled"
	fallbackSelection = "/tmp/q2-snapify.fallback"
)

const (
	catalogModePath    = "/tmp/q2-catalog.mode"
	catalogStatePath   = "/tmp/q2-catalog.state"
	catalogControlPath = "/tmp/q2-catalog.control.sock"
)

// Local Spotify is the Spotify card app's own since Q2 Pod 2.0.2: Snapify plays through Encore only.
func fallbackAllowed(settings) bool { return false }

func localBackend() bool {
	return false
}

func backendName() string {
	if localBackend() {
		return "local"
	}
	return "encore"
}

func useLocalFallback() error { return atomicWrite(fallbackSelection, []byte("local\n")) }

func backendDisplayName() string {
	if !localBackend() {
		return "Encore / Soloist"
	}
	if _, err := os.Stat(fallbackSelection); err == nil {
		return "Local Spotify (automatic fallback)"
	}
	return "Local Spotify"
}

func localControl(command string) error {
	conn, err := net.DialTimeout("unixgram", catalogControlPath, time.Second)
	if err != nil {
		return errors.New("Local Spotify is starting; try again shortly")
	}
	defer conn.Close()
	_, err = conn.Write([]byte(command))
	return err
}

func catalogReady(ctx context.Context, mode string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for {
		b, _ := os.ReadFile(catalogModePath)
		if strings.TrimSpace(string(b)) == mode {
			if _, err := os.Stat(catalogSocket); err == nil {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("Local Spotify did not finish switching; reopen Spotify")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func localBrowse(ctx context.Context, op string, args []string) q2spot.Reply {
	if err := catalogReady(ctx, "local"); err != nil {
		return failure(err.Error())
	}
	r, err := appRequestAt(ctx, catalogSocket, op, args...)
	if err != nil {
		return failure("Local Spotify is unavailable; try again shortly")
	}
	return r
}

func catalogView(raw []byte, now int64) nativeView {
	fields := make(map[string]string)
	for line := range strings.SplitSeq(string(raw), "\n") {
		key, value, found := strings.Cut(line, "=")
		if found {
			fields[key] = value
		}
	}
	number := func(key string) int { n, _ := strconv.Atoi(fields[key]); return n }
	v := nativeView{Track: fields["track"], Title: fields["title"], Artist: fields["artist"], Album: fields["album"],
		Duration: number("duration"), Position: number("position"), Playing: fields["state"] == "playing", Local: true}
	if v.Playing {
		at, _ := strconv.ParseInt(fields["at"], 10, 64)
		if at > 0 && now >= at {
			v.Position += int(now - at)
		}
	}
	v.Position = max(0, min(v.Position, v.Duration))
	if fields["cover"] == "1" {
		v.Cover = catalogStatePath + ".jpg"
	}
	return v
}

// Query the helper's downloaded view, rather than guessing that Spotify's
// ordinary streaming cache is an offline download with a usable licence.
func downloadedTrack(ctx context.Context, uri string) bool {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	cursor := ""
	for pages := 0; pages < 100; pages++ {
		r, err := appRequestAt(ctx, catalogSocket, "downloaded", cursor)
		if err != nil {
			return false
		}
		for _, row := range r.Rows {
			if row.Kind == "track" && row.URI == uri {
				return true
			}
		}
		if r.Cursor == "" || r.Cursor == cursor {
			return false
		}
		cursor = r.Cursor
	}
	return false
}

func encoreBrowse(ctx context.Context, encore *encoreClient, s settings, op string, args []string) q2spot.Reply {
	// Download listing and management belong to the existing helper in both
	// modes. Only actually playing a downloaded item needs its local audio sink.
	switch op {
	case "downloaded", "collections", "collection", "jobs", "jobstatus", "job", "downloadstatus", "download", "savetrack", "downloadliked", "remove":
		r, err := appRequestAt(ctx, catalogSocket, op, args...)
		if err != nil {
			return failure("Spotify download helper is unavailable")
		}
		return r
	case "playdownload", "playcollection":
		if err := useLocalFallback(); err != nil {
			return failure(err.Error())
		}
		_ = encore.control(ctx, "pause")
		return localBrowse(ctx, op, args)
	case "play":
		if fallbackAllowed(s) {
			uri := ""
			if len(args) > 0 {
				uri = args[0]
			}
			if len(args) > 2 && args[2] != "" {
				uri = args[2]
			}
			cached := downloadedTrack(ctx, uri)
			encore.mu.Lock()
			available := encore.ready && encore.conn != nil
			encore.mu.Unlock()
			if cached || !available {
				if err := useLocalFallback(); err != nil {
					return failure(err.Error())
				}
				_ = encore.control(ctx, "pause")
				if cached {
					return localBrowse(ctx, "playdownload", []string{uri})
				}
				return localBrowse(ctx, op, args)
			}
		}
	}
	return encore.browse(ctx, op, args)
}

func switchBackend(ctx context.Context, mode string, s settings, encore *encoreClient) error {
	if mode != "local" && mode != "encore" {
		return errors.New("Choose Local Spotify or Encore")
	}
	if mode == "encore" && s.EncoreURL == "" {
		return errors.New("Set the Encore WebSocket address first")
	}
	if backendName() == mode {
		if mode == "local" {
			if err := os.Remove(backendSelection); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		os.Remove(fallbackSelection)
		return nil
	}
	var previous nativeView
	if localBackend() {
		raw, _ := os.ReadFile(catalogStatePath)
		previous = catalogView(raw, monotonicMS())
	} else {
		previous, _ = encore.snapshot(s, nil)
	}
	if mode == "encore" {
		// Let Soloist import the active local Connect context before the helper
		// is restarted as a silent catalog. Verify track transfer below.
		if previous.Playing {
			_ = encore.command(ctx, "activate", nil)
		}
		_ = localControl("s")
		if err := atomicWrite(backendSelection, []byte("encore\n")); err != nil {
			return err
		}
	} else {
		_ = encore.control(ctx, "pause")
		if err := os.Remove(backendSelection); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	os.Remove(fallbackSelection)
	if !previous.Playing || !spotifyURI(trackURI(previous.Track)) {
		return nil
	}
	if mode == "local" {
		r := localBrowse(ctx, "play", []string{trackURI(previous.Track)})
		if r.Status != "ok" {
			return errors.New(r.Message)
		}
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) && ctx.Err() == nil {
			raw, _ := os.ReadFile(catalogStatePath)
			v := catalogView(raw, monotonicMS())
			// A newly started helper can report Spotify's regional replacement ID.
			// Its accepted Play request selected this track before this fresh state.
			if v.Playing && v.Track != "" {
				_ = localControl("S" + strconv.Itoa(previous.Position))
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	}
	until := time.Now().Add(2 * time.Second)
	for time.Now().Before(until) && ctx.Err() == nil {
		encore.mu.Lock()
		matched := encore.item.URI == trackURI(previous.Track) && encore.playing
		encore.mu.Unlock()
		if matched {
			return encore.command(ctx, "seek", map[string]any{"position_ms": previous.Position})
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := encore.command(ctx, "play", map[string]any{"uri": trackURI(previous.Track)}); err != nil {
		return err
	}
	until = time.Now().Add(3 * time.Second)
	for time.Now().Before(until) && ctx.Err() == nil {
		encore.mu.Lock()
		matched := encore.item.URI == trackURI(previous.Track) && encore.playing
		encore.mu.Unlock()
		if matched {
			return encore.command(ctx, "seek", map[string]any{"position_ms": previous.Position})
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return errors.New("Encore selected; the previous track is still loading")
}

var backendActions = struct {
	sync.Mutex
	items map[string]struct {
		mode    string
		expires time.Time
	}
}{items: make(map[string]struct {
	mode    string
	expires time.Time
})}

func consumeBackendAction(uri string) string {
	backendActions.Lock()
	defer backendActions.Unlock()
	action, ok := backendActions.items[uri]
	delete(backendActions.items, uri)
	if !ok || time.Now().After(action.expires) {
		return ""
	}
	return action.mode
}

func playbackBackendRows() q2spot.Reply {
	current := backendName()
	rows := []q2spot.Row{}
	backendActions.Lock()
	defer backendActions.Unlock()
	if len(backendActions.items) >= 128 {
		clear(backendActions.items)
	}
	for _, mode := range []string{"local", "encore"} {
		title := "Use Local Spotify"
		if mode == "encore" {
			title = "Use Encore / Soloist"
		}
		note := ""
		if current == mode {
			note = "Active"
		}
		// Native Spotify supports album containers, but refetches them on Back.
		// Consume an opaque action once so returning to an old level is read-only.
		uri := "snapify:backend:" + randomString()
		backendActions.items[uri] = struct {
			mode    string
			expires time.Time
		}{mode, time.Now().Add(10 * time.Minute)}
		rows = append(rows, q2spot.Row{Kind: "album", URI: uri, Title: title, Subtitle: note})
	}
	return reply(rows...)
}

func addBackendRow(r q2spot.Reply) q2spot.Reply {
	if r.Status == "ok" {
		r.Rows = append(r.Rows, q2spot.Row{Kind: "album", URI: "snapify:backend", Title: "Playback backend", Subtitle: backendDisplayName()})
	}
	return r
}

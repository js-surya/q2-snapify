package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Snapify browses with the Spotify card app's librespot, run read-only as a silent helper: its own
// cache, a copy of the Spotify app's login, no Spotify Connect discovery and no audio. Playback is
// Encore's.
var cardRoot = "/mnt/mmc"

// spotifyDir is the Spotify card app's folder: .q2/apps/librespot once Q2 Pod has moved it there
// (an app whose q2app says relocatable=1), else .librespot at the card's root. Looked for on each
// use: the App Store can move the app while Snapify runs.
func spotifyDir(card string) string {
	moved := filepath.Join(card, ".q2", "apps", "librespot")
	if info, err := os.Stat(filepath.Join(moved, "q2-librespot")); err == nil && info.Mode().IsRegular() {
		return moved
	}
	return filepath.Join(card, ".librespot")
}

func catalogCache() string { return filepath.Join(cardRoot, ".snapify", "cache") }

const (
	catalogModePath    = "/tmp/q2-catalog.mode"
	catalogStatePath   = "/tmp/q2-catalog.state"
	catalogControlPath = "/tmp/q2-catalog.control.sock"
)

func runCatalog(ctx context.Context) {
	const mode = "encore" // the helper only browses; Encore plays
	for ctx.Err() == nil {
		if webOn.Load() { // Snapify browses by itself: leave the helper's memory free
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		spotifyApp, cache := spotifyDir(cardRoot), catalogCache()
		binary := filepath.Join(spotifyApp, "q2-librespot")
		copyLogin(filepath.Join(spotifyApp, "cache"), cache)
		log, err := os.OpenFile("/tmp/q2-catalog.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return
		}
		childCtx, cancel := context.WithCancel(ctx)
		args := []string{"--disable-discovery", "--name", "Q2-Catalog", "--cache", cache,
			"--browse-socket", catalogSocket, "--control-socket", catalogControlPath, "--status-file", catalogStatePath,
			"--backend", "pipe"}
		command := exec.CommandContext(childCtx, binary, args...)
		catalogProcessOptions(command)
		command.Stdout = io.Discard
		command.Stderr = log
		// A previous root-launched helper may have left sockets that the card
		// app cannot unlink in /tmp. Only remove them after that child has exited.
		os.Remove(catalogSocket)
		os.Remove(catalogControlPath)
		os.Remove(catalogStatePath)
		os.Remove(catalogStatePath + ".jpg")
		os.Remove(catalogModePath)
		if err := command.Start(); err == nil {
			exited := make(chan error, 1)
			go func() { exited <- command.Wait() }()
			ticker := time.NewTicker(200 * time.Millisecond)
			ready := false
		child:
			for {
				select {
				case <-ctx.Done():
					cancel()
					<-exited
					break child
				case <-exited:
					break child
				case <-ticker.C:
					if webOn.Load() {
						cancel()
						<-exited
						break child
					}
					if !ready {
						if _, err := os.Stat(catalogSocket); err == nil {
							if atomicWrite(catalogModePath, []byte(mode+"\n")) == nil {
								os.Chmod(catalogModePath, 0644) // mode contains no account data
								ready = true
							}
						}
					}
				}
			}
			ticker.Stop()
		}
		cancel()
		os.Remove(catalogModePath)
		log.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// catalogInstalled reports whether Snapify can browse: the Spotify card app is on the card and a
// login, the app's or Snapify's copy of it, is there.
func catalogInstalled() bool {
	spotifyApp := spotifyDir(cardRoot)
	if _, err := os.Stat(filepath.Join(spotifyApp, "q2-librespot")); err != nil {
		return false
	}
	return copyLogin(filepath.Join(spotifyApp, "cache"), catalogCache())
}

// copyLogin brings the Spotify app's saved login (librespot's credentials.json) into Snapify's
// cache when it is newer than Snapify's copy. It reports whether Snapify has a login.
func copyLogin(from, to string) bool {
	src, dst := filepath.Join(from, "credentials.json"), filepath.Join(to, "credentials.json")
	theirs, err := os.Stat(src)
	ours, ownErr := os.Stat(dst)
	if err == nil && (ownErr != nil || theirs.ModTime().After(ours.ModTime())) {
		if b, err := os.ReadFile(src); err == nil && os.MkdirAll(to, 0700) == nil && atomicWrite(dst, b) == nil {
			os.Chmod(dst, 0600)
			os.Chtimes(dst, theirs.ModTime(), theirs.ModTime())
			return true
		}
	}
	return ownErr == nil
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
		Duration: number("duration"), Position: number("position"), Playing: fields["state"] == "playing"}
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

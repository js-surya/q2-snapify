package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Snapify browses with the Spotify card app's librespot (Q2 Pod 2.0.2's .librespot), run read-only
// as a silent helper: its own cache, a copy of the Spotify app's login, no Spotify Connect
// discovery and no audio. Playback is Encore's.
const (
	spotifyApp   = "/mnt/mmc/.librespot"
	catalogCache = "/mnt/mmc/.snapify/cache"
)

func runCatalog(ctx context.Context) {
	for ctx.Err() == nil {
		mode := backendName()
		binary := filepath.Join(spotifyApp, "q2-librespot")
		copyLogin(filepath.Join(spotifyApp, "cache"), catalogCache)
		log, err := os.OpenFile("/tmp/q2-catalog.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return
		}
		childCtx, cancel := context.WithCancel(ctx)
		args := []string{"--disable-discovery", "--name", "Q2-Catalog", "--cache", catalogCache,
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
		changed := false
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
					if backendName() != mode {
						changed = true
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
		if changed {
			continue
		}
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
	if _, err := os.Stat(filepath.Join(spotifyApp, "q2-librespot")); err != nil {
		return false
	}
	return copyLogin(filepath.Join(spotifyApp, "cache"), catalogCache)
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

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func runCatalog(ctx context.Context) {
	for ctx.Err() == nil {
		mode := backendName()
		binary := "/mnt/mmc/.snapify/q2-catalog"
		log, err := os.OpenFile("/tmp/q2-catalog.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return
		}
		childCtx, cancel := context.WithCancel(ctx)
		refusals := newRefusalWatch("/tmp/q2-catalog.log")
		args := []string{"--disable-discovery", "--name", "Q2-Catalog", "--cache", "/mnt/mmc/.spotify/cache",
			"--browse-socket", catalogSocket, "--control-socket", catalogControlPath, "--status-file", catalogStatePath}
		if mode == "local" {
			args = append(args, "--backend", "subprocess", "--device", "/bin/sh /mnt/mmc/.snapify/spotify-backup/aplay.sh",
				"--volume-ctrl", "fixed", "--initial-volume", "100")
		} else {
			args = append(args, "--backend", "pipe")
		}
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
					if mode == "local" && refusals.seen() {
						if switched, err := markRefused(); err == nil && switched {
							changed = true
							cancel()
							<-exited
							break child
						}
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

func catalogInstalled() bool {
	_, err := os.Stat(filepath.Join("/mnt/mmc/.snapify", "q2-catalog"))
	return err == nil
}

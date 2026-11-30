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
		binary := "/mnt/mmc/.snapify/q2-catalog"
		log, err := os.OpenFile("/tmp/q2-catalog.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return
		}
		command := exec.CommandContext(ctx, binary, "--disable-discovery", "--name", "Q2-Catalog", "--cache", "/mnt/mmc/.spotify/cache", "--backend", "pipe", "--browse-socket", catalogSocket, "--control-socket", "/tmp/q2-catalog.control.sock", "--status-file", "/tmp/q2-catalog.state")
		catalogProcessOptions(command)
		command.Stdout = io.Discard
		command.Stderr = log
		command.Run()
		log.Close()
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

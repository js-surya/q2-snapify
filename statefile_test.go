package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The firmware reads the player's state and the QR page's code from one file: neither writer may
// take out the other's lines.
func TestStateFileKeepsTheQRCodeWhileThePlayerWrites(t *testing.T) {
	f := &stateFile{path: filepath.Join(t.TempDir(), "state")}
	read := func() string { b, _ := os.ReadFile(f.path); return string(b) }
	f.setPlayer("state=paused\n")
	f.setPair("addr=1.2.3.4:8888\nqr=00ff\n")
	f.setPlayer("state=playing\n")
	if got := read(); got != "addr=1.2.3.4:8888\nqr=00ff\nstate=playing\n" {
		t.Fatalf("while pairing: %q", got)
	}
	f.setPair("")
	if got := read(); got != "state=playing\n" {
		t.Fatalf("after pairing: %q", got)
	}
}

func TestQRCodeFitsWhatTheFirmwareReads(t *testing.T) {
	lines, err := pairLines("192.168.100.200:8888", "spotify", "123456", strings.Repeat("n", 120))
	if err != nil || len(lines) > 800 { // of 1534 bytes, the rest for the player's
		t.Fatalf("%d bytes, %v", len(lines), err)
	}
}

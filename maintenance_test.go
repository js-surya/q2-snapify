package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupVerificationRejectsChangedOriginals(t *testing.T) {
	dir := t.TempDir()
	var manifest strings.Builder
	for _, name := range []string{"librespot", "run", "aplay.sh"} {
		data := []byte("original " + name)
		os.WriteFile(filepath.Join(dir, name), data, 0600)
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256(data), name)
	}
	os.WriteFile(filepath.Join(dir, "manifest.sha256"), []byte(manifest.String()), 0600)
	if err := verifySpotifyBackup(dir); err != nil {
		t.Fatal("valid backup was rejected", err)
	}
	os.WriteFile(filepath.Join(dir, "librespot"), []byte("changed original"), 0600)
	if err := verifySpotifyBackup(dir); err == nil {
		t.Fatal("a changed original player passed backup validation")
	}
}

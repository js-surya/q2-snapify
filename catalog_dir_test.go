package main

import (
	"os"
	"path/filepath"
	"testing"
)

func putSpotify(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "q2-librespot"), []byte("x"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestSpotifyDirAtTheRoot(t *testing.T) {
	card := t.TempDir()
	putSpotify(t, filepath.Join(card, ".librespot"))
	if got, want := spotifyDir(card), filepath.Join(card, ".librespot"); got != want {
		t.Fatalf("spotifyDir = %q, want %q", got, want)
	}
}

// Q2 Pod moves a relocatable Spotify app into .q2/apps: Snapify still finds it.
func TestSpotifyDirMoved(t *testing.T) {
	card := t.TempDir()
	putSpotify(t, filepath.Join(card, ".q2", "apps", "librespot"))
	if got, want := spotifyDir(card), filepath.Join(card, ".q2", "apps", "librespot"); got != want {
		t.Fatalf("spotifyDir = %q, want %q", got, want)
	}
}

// Both there (a move not finished): the copy Q2 Pod runs, under .q2/apps.
func TestSpotifyDirPrefersTheMovedApp(t *testing.T) {
	card := t.TempDir()
	putSpotify(t, filepath.Join(card, ".librespot"))
	putSpotify(t, filepath.Join(card, ".q2", "apps", "librespot"))
	if got, want := spotifyDir(card), filepath.Join(card, ".q2", "apps", "librespot"); got != want {
		t.Fatalf("spotifyDir = %q, want %q", got, want)
	}
}

// The App Store's records in .q2/apps (librespot.tag, a folder without the app) are not the app.
func TestSpotifyDirIgnoresAnEmptyMovedFolder(t *testing.T) {
	card := t.TempDir()
	putSpotify(t, filepath.Join(card, ".librespot"))
	if err := os.MkdirAll(filepath.Join(card, ".q2", "apps", "librespot"), 0755); err != nil {
		t.Fatal(err)
	}
	if got, want := spotifyDir(card), filepath.Join(card, ".librespot"); got != want {
		t.Fatalf("spotifyDir = %q, want %q", got, want)
	}
}

func TestCatalogInstalledAfterTheMove(t *testing.T) {
	card := t.TempDir()
	old := cardRoot
	cardRoot = card
	t.Cleanup(func() { cardRoot = old })
	if catalogInstalled() {
		t.Fatal("installed with no Spotify app on the card")
	}
	app := filepath.Join(card, ".q2", "apps", "librespot")
	putSpotify(t, app)
	if err := os.MkdirAll(filepath.Join(app, "cache"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "cache", "credentials.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if !catalogInstalled() {
		t.Fatal("not installed with the Spotify app and its login in .q2/apps/librespot")
	}
	if _, err := os.Stat(filepath.Join(card, ".snapify", "cache", "credentials.json")); err != nil {
		t.Fatalf("the login was not copied: %v", err)
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCopyLoginKeepsItNewest(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "spotify"), filepath.Join(dir, "snapify")
	if copyLogin(src, dst) {
		t.Fatal("a login was found where Spotify has none")
	}
	os.MkdirAll(src, 0700)
	os.WriteFile(filepath.Join(src, "credentials.json"), []byte(`{"a":1}`), 0600)
	if !copyLogin(src, dst) {
		t.Fatal("Spotify's login was not copied")
	}
	b, _ := os.ReadFile(filepath.Join(dst, "credentials.json"))
	info, _ := os.Stat(filepath.Join(dst, "credentials.json"))
	if string(b) != `{"a":1}` || info.Mode().Perm() != 0600 {
		t.Fatalf("copied %q with %v", b, info.Mode())
	}
	later := time.Now().Add(time.Minute)
	os.WriteFile(filepath.Join(src, "credentials.json"), []byte(`{"a":2}`), 0600)
	os.Chtimes(filepath.Join(src, "credentials.json"), later, later)
	copyLogin(src, dst)
	if b, _ := os.ReadFile(filepath.Join(dst, "credentials.json")); string(b) != `{"a":2}` {
		t.Fatalf("a newer Spotify login was not taken: %q", b)
	}
	os.Remove(filepath.Join(src, "credentials.json"))
	if !copyLogin(src, dst) {
		t.Fatal("Snapify's own copy stops counting once Spotify signs out")
	}
}

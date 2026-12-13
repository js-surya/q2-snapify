package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appendLog(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestRefusalWatchSeesOnlyNewRefusals(t *testing.T) {
	log := filepath.Join(t.TempDir(), "catalog.log")
	appendLog(t, log, "old run: error audio key 0/1 for track\n")
	w := newRefusalWatch(log)
	if w.seen() {
		t.Fatal("a refusal logged before the watch began counts")
	}
	appendLog(t, log, "[INFO] Loading track\n")
	if w.seen() {
		t.Fatal("ordinary log lines count as a refusal")
	}
	appendLog(t, log, "[ERROR] error audio ke")
	if w.seen() {
		t.Fatal("half a line counts as a refusal")
	}
	appendLog(t, log, "y 0/1 for track\n")
	if !w.seen() {
		t.Fatal("a refusal split across two reads was missed")
	}
}

func TestRefusalWatchMissingLog(t *testing.T) {
	w := newRefusalWatch(filepath.Join(t.TempDir(), "none.log"))
	if w.seen() {
		t.Fatal("a missing log counts as a refusal")
	}
}

func TestMarkRefusedTurnsOffFallbackAndPrefersEncore(t *testing.T) {
	dir := t.TempDir()
	defer swapPaths(dir)()
	if err := os.WriteFile(fallbackSelection, []byte("local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := save(settingsFile, settings{EncoreURL: "ws://encore.example:8687", FallbackLocal: true}); err != nil {
		t.Fatal(err)
	}
	if localRefused() {
		t.Fatal("refused before any refusal")
	}
	switched, err := markRefused()
	if err != nil {
		t.Fatal(err)
	}
	if !localRefused() || !switched {
		t.Fatalf("refused=%v switched=%v, want both", localRefused(), switched)
	}
	if _, err := os.Stat(fallbackSelection); err == nil {
		t.Fatal("the automatic fallback is still selected")
	}
	if b, _ := os.ReadFile(backendSelection); strings.TrimSpace(string(b)) != "encore" {
		t.Fatal("Encore was not selected")
	}
	s, _ := load(settingsFile)
	if s.FallbackLocal {
		t.Fatal("automatic local fallback stays on for a refused account")
	}
}

func TestMarkRefusedWithoutEncoreStaysLocal(t *testing.T) {
	dir := t.TempDir()
	defer swapPaths(dir)()
	if err := save(settingsFile, settings{}); err != nil {
		t.Fatal(err)
	}
	switched, err := markRefused()
	if err != nil || switched {
		t.Fatalf("switched=%v err=%v, want no switch without Encore", switched, err)
	}
	if _, err := os.Stat(backendSelection); err == nil {
		t.Fatal("Encore selected without an Encore address")
	}
	if !localRefused() {
		t.Fatal("the refusal was not remembered")
	}
}

func TestRefusedAccountGetsNoLocalFallback(t *testing.T) {
	dir := t.TempDir()
	defer swapPaths(dir)()
	if !fallbackAllowed(settings{FallbackLocal: true}) {
		t.Fatal("fallback blocked before any refusal")
	}
	if _, err := markRefused(); err != nil {
		t.Fatal(err)
	}
	if fallbackAllowed(settings{FallbackLocal: true}) {
		t.Fatal("fallback allowed for a refused account")
	}
	clearRefused()
	if localRefused() {
		t.Fatal("Check again did not clear the refusal")
	}
}

func swapPaths(dir string) func() {
	oldMarker, oldSettings, oldBackend, oldFallback := refusedMarker, settingsFile, backendSelection, fallbackSelection
	refusedMarker = filepath.Join(dir, "local-refused")
	settingsFile = filepath.Join(dir, "settings.json")
	backendSelection = filepath.Join(dir, "encore-enabled")
	fallbackSelection = filepath.Join(dir, "fallback")
	return func() {
		refusedMarker, settingsFile, backendSelection, fallbackSelection = oldMarker, oldSettings, oldBackend, oldFallback
	}
}

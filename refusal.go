package main

import (
	"bytes"
	"errors"
	"io"
	"os"
)

// Spotify refuses some accounts' audio keys to librespot (librespot-org/librespot#1649), so
// Local Spotify can browse but never play. Encore plays through Spotify's own client and is
// unaffected. Snapify remembers the refusal on the card, turns the automatic local fallback off
// and moves to Encore when it is set up.
const refusalText = "error audio key"

var (
	refusedMarker = "/mnt/mmc/.snapify/local-refused"
	settingsFile  = "/mnt/mmc/.snapify/settings.json"
)

// refusalWatch reads only what the catalog helper logs after it was made.
type refusalWatch struct {
	path   string
	offset int64
	tail   []byte
}

func newRefusalWatch(path string) *refusalWatch {
	w := &refusalWatch{path: path}
	if info, err := os.Stat(path); err == nil {
		w.offset = info.Size()
	}
	return w
}

func (w *refusalWatch) seen() bool {
	f, err := os.Open(w.path)
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err := f.Seek(w.offset, io.SeekStart); err != nil {
		return false
	}
	fresh, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil || len(fresh) == 0 {
		return false
	}
	w.offset += int64(len(fresh))
	text := append(w.tail, fresh...)
	found := bytes.Contains(text, []byte(refusalText))
	keep := len(refusalText) - 1
	if len(text) > keep {
		text = text[len(text)-keep:]
	}
	w.tail = append([]byte(nil), text...)
	return found
}

func localRefused() bool {
	_, err := os.Stat(refusedMarker)
	return err == nil
}

func clearRefused() { os.Remove(refusedMarker) }

func fallbackAllowed(s settings) bool { return s.FallbackLocal && !localRefused() }

// markRefused records the refusal, turns the automatic fallback off and selects Encore when its
// address is set. It reports whether it selected Encore.
func markRefused() (bool, error) {
	if err := atomicWrite(refusedMarker, []byte("1\n")); err != nil {
		return false, err
	}
	os.Remove(fallbackSelection)
	s, err := load(settingsFile)
	if err != nil {
		return false, err
	}
	if s.FallbackLocal {
		s.FallbackLocal = false
		if err := save(settingsFile, s); err != nil {
			return false, err
		}
	}
	if s.EncoreURL == "" {
		return false, nil
	}
	if err := atomicWrite(backendSelection, []byte("encore\n")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

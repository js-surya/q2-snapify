package main

import "sync"

// stateFile is the app's status file, which the firmware reads for two things: what is playing, and
// the QR code page's code while a phone setup is open. The QR lines go first, since the firmware
// reads only the file's start.
type stateFile struct {
	path         string
	mu           sync.Mutex
	pair, player string
}

var status = &stateFile{path: "/tmp/q2-snapify.state", player: "state=none\n"}

func (f *stateFile) setPlayer(lines string) error { return f.set(&f.player, lines) }
func (f *stateFile) setPair(lines string) error   { return f.set(&f.pair, lines) }

func (f *stateFile) set(part *string, lines string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	*part = lines
	return atomicWrite(f.path, []byte(f.pair+f.player))
}

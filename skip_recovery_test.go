package main

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"
)

// stallSink blocks its first write for a while, as a decoder that is still
// starting does, then accepts everything.
type stallSink struct {
	mu      sync.Mutex
	stall   time.Duration
	writes  int
	stalled bool
}

func (s *stallSink) Write(b []byte) (int, error) {
	s.mu.Lock()
	first := !s.stalled
	s.stalled = true
	s.mu.Unlock()
	if first {
		time.Sleep(s.stall)
	}
	s.mu.Lock()
	s.writes++
	s.mu.Unlock()
	return len(b), nil
}
func (s *stallSink) Close() error { return nil }
func (s *stallSink) count() int   { s.mu.Lock(); defer s.mu.Unlock(); return s.writes }

// feed sends 20 ms chunks at the live pace until the deadline or an error.
func feed(q *queuedOutput, d time.Duration) error {
	start := time.Now()
	for i := int64(0); time.Since(start) < d; i++ {
		if _, err := q.WriteAt(int64(time.Second)+i*int64(20*time.Millisecond), make([]byte, 64)); err != nil {
			return err
		}
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * 20 * time.Millisecond)))
	}
	return nil
}

func TestBriefOutputStallDropsLateAudioAndRecovers(t *testing.T) {
	sink := &stallSink{stall: 700 * time.Millisecond}
	q := newQueuedOutput(context.Background(), sink, format{44100, 32, 2, true}, streamOptions{BufferMS: 150})
	defer q.Close()
	if err := feed(q, 2*time.Second); err != nil {
		t.Fatal("a decoder that starts slowly should not end the stream:", err)
	}
	if n := sink.count(); n < 40 || n > 95 {
		t.Fatalf("wrote %d of ~100 chunks: late audio should be dropped, the rest played", n)
	}
}

func TestStuckOutputStillReconnects(t *testing.T) {
	sink := &bufferTestSink{closed: make(chan struct{}), block: true}
	q := newQueuedOutput(context.Background(), sink, format{44100, 32, 2, true}, streamOptions{BufferMS: 150, StuckAfter: 400 * time.Millisecond})
	defer q.Close()
	done := make(chan error, 1)
	go func() { done <- feed(q, 5*time.Second) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a stuck output must end the stream so it can restart")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a stuck output hung the stream")
	}
}

func TestTrackChangesKeepThePipeline(t *testing.T) {
	for cmd, stops := range map[string]bool{"n": false, "b": false, "P": false, "p": false, "s": true, "S1000": true} {
		if stopsAudioFor(cmd) != stops {
			t.Errorf("command %q: stops audio = %v, want %v", cmd, !stops, stops)
		}
	}
}

var _ io.WriteCloser = (*stallSink)(nil)

func TestBriefRemotePauseKeepsThePipeline(t *testing.T) {
	now := time.Now()
	playing := nativeView{Playing: true}
	paused := nativeView{}
	local := nativeView{Local: true, Playing: true}
	if pauseStopsAudio(playing, time.Time{}, now) {
		t.Fatal("playing never stops audio")
	}
	if pauseStopsAudio(paused, now.Add(-time.Second), now) {
		t.Fatal("a pause under 1.5 s, as Spotify reports while restarting a track, keeps the pipeline")
	}
	if !pauseStopsAudio(paused, now.Add(-2*time.Second), now) {
		t.Fatal("a real pause stops audio")
	}
	if !pauseStopsAudio(local, time.Time{}, now) {
		t.Fatal("local playback stops Snapify audio at once")
	}
}

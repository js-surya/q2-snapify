package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

type bufferTestSink struct {
	writes chan []byte
	closed chan struct{}
	once   sync.Once
	block  bool
}

func (s *bufferTestSink) Write(b []byte) (int, error) {
	if s.block {
		<-s.closed
		return 0, io.ErrClosedPipe
	}
	s.writes <- append([]byte(nil), b...)
	return len(b), nil
}
func (s *bufferTestSink) Close() error { s.once.Do(func() { close(s.closed) }); return nil }

func TestJitterBufferOwnsChunksAndDelaysInitialPlayback(t *testing.T) {
	sink := &bufferTestSink{writes: make(chan []byte, 4), closed: make(chan struct{})}
	q := newQueuedOutput(context.Background(), sink, format{44100, 24, 2, false}, streamOptions{BufferMS: 150})
	defer q.Close()
	started := time.Now()
	chunk := []byte{1, 2, 3}
	if _, err := q.WriteAt(int64(time.Second), chunk); err != nil {
		t.Fatal(err)
	}
	chunk[0] = 99 // network read storage can be reused immediately
	if _, err := q.WriteAt(int64(time.Second+20*time.Millisecond), []byte{4, 5}); err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]byte{{1, 2, 3}, {4, 5}} {
		select {
		case got := <-sink.writes:
			if !bytes.Equal(got, want) {
				t.Fatalf("buffer changed audio: %x != %x", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("buffer did not play audio")
		}
	}
	if time.Since(started) < 140*time.Millisecond {
		t.Fatal("startup buffer was skipped")
	}
}

func TestTimestampResetRequiresLiveReconnect(t *testing.T) {
	sink := &bufferTestSink{writes: make(chan []byte, 4), closed: make(chan struct{})}
	q := newQueuedOutput(context.Background(), sink, format{44100, 16, 2, false}, streamOptions{BufferMS: 150})
	defer q.Close()
	q.WriteAt(int64(2*time.Second), []byte{1})
	if _, err := q.WriteAt(int64(time.Second), []byte{2}); err == nil {
		t.Fatal("a reset timestamp should resynchronise instead of playing stale data")
	}
}

func TestBufferCancellationReleasesBlockedOutput(t *testing.T) {
	sink := &bufferTestSink{closed: make(chan struct{}), block: true}
	q := newQueuedOutput(context.Background(), sink, format{44100, 16, 2, false}, streamOptions{BufferMS: 1})
	q.WriteAt(int64(time.Second), []byte{1})
	time.Sleep(10 * time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- q.Close() }()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stopping a blocked audio sink hung")
	}
}

func BenchmarkPacketReaderReuse(b *testing.B) {
	var data bytes.Buffer
	sendPacket(&data, audioMessage, 1, make([]byte, 4096))
	reader := bytes.NewReader(data.Bytes())
	var packets packetReader
	packets.read(reader)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reader.Reset(data.Bytes())
		if _, _, err := packets.read(reader); err != nil {
			b.Fatal(err)
		}
	}
}

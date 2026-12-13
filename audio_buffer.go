package main

import (
	"context"
	"errors"
	"io"
	"math/bits"
	"sync"
	"time"
)

type streamReport struct {
	Rate        int   `json:"rate"`
	Bits        int   `json:"bits"`
	BufferMS    int   `json:"buffer_ms"`
	DelayMS     int   `json:"estimated_delay_ms"`
	MaxJitterMS int   `json:"max_jitter_ms"`
	Chunks      int64 `json:"chunks"`
	// Depth is what the samples show about the current track, from depthCheck.
	Depth string `json:"depth,omitempty"`
}

type streamOptions struct {
	BufferMS int
	Report   func(streamReport)
}

type queuedChunk struct {
	data   []byte
	due    time.Time
	jitter int
}

type queuedOutput struct {
	ctx             context.Context
	cancel          context.CancelFunc
	inner           io.WriteCloser
	jobs            chan queuedChunk
	pool            chan []byte
	done            chan struct{}
	mu              sync.Mutex
	err             error
	first, previous int64
	began, arrived  time.Time
	options         streamOptions
	format          format
}

func newQueuedOutput(ctx context.Context, inner io.WriteCloser, f format, options streamOptions) *queuedOutput {
	ctx, cancel := context.WithCancel(ctx)
	q := &queuedOutput{ctx: ctx, cancel: cancel, inner: inner, format: f, options: options,
		jobs: make(chan queuedChunk, 64), pool: make(chan []byte, 64), done: make(chan struct{})}
	go q.run()
	return q
}

func (q *queuedOutput) failure() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return q.err
	}
	return q.ctx.Err()
}

func (q *queuedOutput) Write(data []byte) (int, error) { return q.WriteAt(0, data) }

func (q *queuedOutput) WriteAt(stamp int64, data []byte) (int, error) {
	if q.ctx.Err() != nil {
		return 0, q.failure()
	}
	now := time.Now()
	if q.began.IsZero() {
		q.first, q.previous, q.began, q.arrived = stamp, stamp, now, now
	}
	if stamp < q.previous || now.Sub(q.arrived) > 2*time.Second {
		return 0, errors.New("audio stalled; reconnecting at the live stream")
	}
	due := q.began.Add(time.Duration(q.options.BufferMS)*time.Millisecond + time.Duration(stamp-q.first))
	if stamp == 0 { // useful for sources without timestamps; still bound startup buffering
		due = now.Add(time.Duration(q.options.BufferMS) * time.Millisecond)
	}
	limit := time.Duration(max(250, q.options.BufferMS)) * time.Millisecond
	if now.Sub(due) > limit || due.Sub(now) > time.Duration(q.options.BufferMS)*time.Millisecond+2*time.Second {
		return 0, errors.New("stale audio discarded; reconnecting at the live stream")
	}
	jitter := int((now.Sub(q.arrived) - time.Duration(stamp-q.previous)) / time.Millisecond)
	q.previous, q.arrived = stamp, now
	var buffer []byte
	select {
	case buffer = <-q.pool:
	default:
	}
	if cap(buffer) < len(data) {
		capacity := max(8192, 1<<bits.Len(uint(max(1, len(data))-1)))
		buffer = make([]byte, len(data), capacity)
	}
	buffer = buffer[:len(data)]
	copy(buffer, data)
	select {
	case q.jobs <- queuedChunk{buffer, due, max(0, jitter)}:
		return len(data), nil
	case <-q.ctx.Done():
		return 0, q.failure()
	}
}

func (q *queuedOutput) run() {
	defer close(q.done)
	defer q.cancel()
	report := streamReport{Rate: q.format.rate, Bits: q.format.bits, BufferMS: q.options.BufferMS}
	var lastReport time.Time
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	setError := func(err error) {
		q.mu.Lock()
		q.err = err
		q.mu.Unlock()
	}
	for {
		select {
		case <-q.ctx.Done():
			return
		case chunk := <-q.jobs:
			if until := time.Until(chunk.due); until > 0 {
				timer.Reset(until)
				select {
				case <-q.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			if time.Since(chunk.due) > time.Duration(max(250, q.options.BufferMS))*time.Millisecond {
				setError(errors.New("audio output fell behind the live stream"))
				return
			}
			n, err := q.inner.Write(chunk.data)
			if err == nil && n != len(chunk.data) {
				err = io.ErrShortWrite
			}
			if err != nil {
				setError(err)
				return
			}
			report.Chunks++
			report.MaxJitterMS = max(report.MaxJitterMS, chunk.jitter)
			select {
			case q.pool <- chunk.data:
			default:
			}
			if q.options.Report != nil && time.Since(lastReport) >= 250*time.Millisecond {
				report.DelayMS = q.options.BufferMS
				if sink, ok := q.inner.(interface{ Latency() time.Duration }); ok {
					report.DelayMS += int(sink.Latency() / time.Millisecond)
				}
				q.options.Report(report)
				lastReport = time.Now()
			}
		}
	}
}

func (q *queuedOutput) Close() error {
	q.cancel()
	err := q.inner.Close() // release a writer blocked on ALSA before waiting for it
	<-q.done
	return err
}

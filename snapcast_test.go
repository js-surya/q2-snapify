package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sized(data []byte) []byte {
	return append(wire.AppendUint32(nil, uint32(len(data))), data...)
}

func TestStreamPreservesAudioChunks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	header := make([]byte, 42)
	copy(header, "fLaC")
	header[4], header[7] = 128, 34
	binary.BigEndian.PutUint64(header[18:], 44100<<44|1<<41|23<<36)
	data := []byte{0xff, 0xf8, 1, 2, 3}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		kind, _, err := readPacket(conn)
		if err != nil || kind != helloMessage {
			return
		}
		sendPacket(conn, codecMessage, 1, append(sized([]byte("flac")), sized(header)...))
		sendPacket(conn, audioMessage, 2, append(make([]byte, 8), sized(data)...))
		sendPacket(conn, codecMessage, 3, append(sized([]byte("flac")), sized(header)...))
		sendPacket(conn, audioMessage, 4, append(make([]byte, 8), sized(data)...))
	}()

	out := new(testOutput)
	var status string
	starts := 0
	err = (client{listener.Addr().String(), "test"}).stream(ctx, false,
		func(s string) { status = s }, func(got format, h []byte) (io.WriteCloser, error) {
			starts++
			if got != (format{44100, 24, 2, false}) || !bytes.Equal(header, h) {
				t.Fatalf("wrong source format: %v", got)
			}
			return out, nil
		})
	if err != io.EOF || status != "FLAC  44100 Hz  24 bit" || !bytes.Equal(out.Bytes(), append(append([]byte(nil), data...), data...)) || !out.closed || starts != 1 {
		t.Fatalf("unexpected stream state: %q, %v, %x, closed=%v", status, err, out.Bytes(), out.closed)
	}
}

type testOutput struct {
	bytes.Buffer
	closed bool
}

func TestRelayDeliversUnchangedFLAC(t *testing.T) {
	source, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	header := make([]byte, 42)
	copy(header, "fLaC")
	header[4], header[7] = 128, 34
	binary.BigEndian.PutUint64(header[18:], 44100<<44|1<<41|15<<36)
	chunk := []byte{0xff, 0xf8, 1, 2, 3}
	go func() {
		conn, err := source.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second))
		if kind, _, err := readPacket(conn); err == nil && kind == helloMessage {
			sendPacket(conn, codecMessage, 1, append(sized([]byte("flac")), sized(header)...))
			sendPacket(conn, audioMessage, 2, append(make([]byte, 8), sized(chunk)...))
		}
	}()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relayFLAC(w, r, client{source.Addr().String(), "test-relay"})
	}))
	defer srv.Close()
	httpClient := &http.Client{Timeout: 2 * time.Second}
	resp, err := httpClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "audio/flac" ||
		len(resp.TransferEncoding) != 0 || !bytes.Equal(got, append(header, chunk...)) {
		t.Fatalf("unexpected HTTP stream: %v, %d, %v, %x", err, resp.StatusCode, resp.Header, got)
	}
}

func (t *testOutput) Close() error {
	t.closed = true
	return nil
}

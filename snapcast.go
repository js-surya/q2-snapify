package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

const (
	codecMessage    = 1
	audioMessage    = 2
	settingsMessage = 3
	timeMessage     = 4
	helloMessage    = 5
	errorMessage    = 8
)

var wire = binary.LittleEndian

type format struct {
	rate, bits, channels int
	// raw is Snapcast's codec=pcm: interleaved little-endian integer samples
	// after a WAV header, instead of FLAC frames.
	raw bool
}

func (f format) String() string {
	codec := "FLAC"
	if f.raw {
		codec = "PCM"
	}
	return fmt.Sprintf("%s  %d Hz  %d bit", codec, f.rate, f.bits)
}

func sendPacket(w io.Writer, kind, id uint16, data []byte) error {
	packet := make([]byte, 26+len(data))
	now := time.Now()
	wire.PutUint16(packet, kind)
	wire.PutUint16(packet[2:], id)
	wire.PutUint32(packet[6:], uint32(now.Unix()))
	wire.PutUint32(packet[10:], uint32(now.Nanosecond()/1000))
	wire.PutUint32(packet[22:], uint32(len(data)))
	copy(packet[26:], data)
	_, err := w.Write(packet)
	return err
}

func readPacket(r io.Reader) (uint16, []byte, error) {
	return new(packetReader).read(r)
}

// One reader belongs to one stream. Audio chunks are consumed before the next
// read, so their storage can be reused instead of allocated fifty times a second.
type packetReader struct {
	header [26]byte
	body   []byte
}

func (p *packetReader) read(r io.Reader) (uint16, []byte, error) {
	if _, err := io.ReadFull(r, p.header[:]); err != nil {
		return 0, nil, err
	}
	n := wire.Uint32(p.header[22:])
	if n > 1<<20 {
		return 0, nil, errors.New("oversized Snapcast message")
	}
	if cap(p.body) < int(n) {
		p.body = make([]byte, n)
	}
	p.body = p.body[:n]
	_, err := io.ReadFull(r, p.body)
	return wire.Uint16(p.header[:]), p.body, err
}

func takeString(b []byte) ([]byte, []byte, error) {
	if len(b) < 4 || wire.Uint32(b) > uint32(len(b)-4) {
		return nil, nil, errors.New("invalid Snapcast message length")
	}
	size := int(wire.Uint32(b))
	return b[4 : 4+size], b[4+size:], nil
}

func streamFormat(b []byte) (format, []byte, error) {
	codec, rest, err := takeString(b)
	if err != nil {
		return format{}, nil, err
	}
	if string(codec) == "pcm" {
		return pcmStreamFormat(rest)
	}
	if string(codec) != "flac" {
		return format{}, nil, fmt.Errorf("configure Snapcast for FLAC or PCM (server sent %q)", codec)
	}
	header, _, err := takeString(rest)
	if err != nil || len(header) < 42 || string(header[:4]) != "fLaC" ||
		header[4]&0x7f != 0 || !equalStreamInfoLength(header[5:8]) {
		return format{}, nil, errors.New("invalid FLAC stream header")
	}
	packed := binary.BigEndian.Uint64(header[18:26])
	f := format{int(packed >> 44), int(packed>>36&31) + 1, int(packed>>41&7) + 1, false}
	if f.channels != 2 || (f.bits != 16 && f.bits != 24) || f.rate < 8000 || f.rate > 192000 {
		return format{}, nil, fmt.Errorf("unsupported stream format: %d Hz, %d bit, %d channels", f.rate, f.bits, f.channels)
	}
	return f, header, nil
}

// pcmStreamFormat reads the WAV header Snapcast sends for codec=pcm. Only 16-bit
// and 32-bit integer samples are accepted: Snapcast's 24-bit PCM uses four-byte
// samples while its header says 24 bits, which a raw decoder would misread.
func pcmStreamFormat(rest []byte) (format, []byte, error) {
	header, _, err := takeString(rest)
	if err != nil || len(header) < 44 || string(header[:4]) != "RIFF" || string(header[8:16]) != "WAVEfmt " ||
		wire.Uint16(header[20:]) != 1 {
		return format{}, nil, errors.New("invalid PCM stream header")
	}
	f := format{int(wire.Uint32(header[24:])), int(wire.Uint16(header[34:])), int(wire.Uint16(header[22:])), true}
	if f.bits == 24 {
		return format{}, nil, errors.New("24-bit Snapcast PCM is ambiguous: use sampleformat=44100:32:2")
	}
	if f.channels != 2 || (f.bits != 16 && f.bits != 32) || f.rate < 8000 || f.rate > 192000 ||
		int(wire.Uint16(header[32:])) != f.channels*f.bits/8 {
		return format{}, nil, fmt.Errorf("unsupported stream format: %d Hz, %d bit, %d channels", f.rate, f.bits, f.channels)
	}
	return f, header, nil
}

func equalStreamInfoLength(b []byte) bool { return b[0] == 0 && b[1] == 0 && b[2] == 34 }

type client struct {
	addr, id string
}

// snapcastHTTP carries WebSocket audio. main replaces it with the client that
// trusts the card's CA bundle. It has no overall timeout: the stream is long-lived.
var snapcastHTTP = &http.Client{}

// encoreStreamAddress is Snapcast's audio WebSocket as Encore forwards it:
// the Encore control address with the path /stream.
func encoreStreamAddress(encore string) string {
	u, err := url.Parse(strings.TrimSpace(encore))
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/stream"}).String()
}

// dialSnapcast opens a host:port stream, or a ws:// or wss:// Snapcast WebSocket
// whose binary frames carry the same messages.
func dialSnapcast(ctx context.Context, addr string) (net.Conn, error) {
	if strings.HasPrefix(addr, "ws://") || strings.HasPrefix(addr, "wss://") {
		dialCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		ws, response, err := websocket.Dial(dialCtx, addr, &websocket.DialOptions{HTTPClient: snapcastHTTP})
		if err != nil {
			if response != nil && response.StatusCode == http.StatusNotFound {
				return nil, errors.New("Encore has no audio stream: turn on its Listener")
			}
			return nil, err
		}
		ws.SetReadLimit(1 << 20)
		return websocket.NetConn(ctx, ws, websocket.MessageBinary), nil
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	return dialer.DialContext(ctx, "tcp", addr)
}

func (c client) stream(ctx context.Context, probe bool, update func(string), start func(format, []byte) (io.WriteCloser, error)) error {
	return c.streamWithOptions(ctx, probe, update, start, streamOptions{})
}

func (c client) streamWithOptions(ctx context.Context, probe bool, update func(string), start func(format, []byte) (io.WriteCloser, error), options streamOptions) error {
	conn, err := dialSnapcast(ctx, c.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	hello, err := json.Marshal(map[string]any{
		"Arch": "mipsel", "ClientName": "Snapify", "HostName": "Q2 Snapify",
		"ID": c.id, "MAC": c.id, "OS": "Linux", "Instance": 1,
		"SnapStreamProtocolVersion": 2, "Version": "0.1.0",
	})
	if err != nil {
		return err
	}
	payload := make([]byte, 4+len(hello))
	wire.PutUint32(payload, uint32(len(hello)))
	copy(payload[4:], hello)
	if err := sendPacket(conn, helloMessage, 1, payload); err != nil {
		return err
	}

	pings, stopPings := context.WithCancel(ctx)
	defer stopPings()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for id := uint16(2); ; id++ {
			select {
			case <-pings.Done():
				return
			case <-t.C:
				conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
				if sendPacket(conn, timeMessage, id, make([]byte, 8)) != nil {
					conn.Close()
					return
				}
			}
		}
	}()

	var audio io.WriteCloser
	closeAudio := func() {
		if audio != nil {
			audio.Close()
			audio = nil
		}
	}
	defer closeAudio()
	var f format
	var header []byte
	var muted bool
	var status string
	var packets packetReader
	show := func(text string) {
		if status != text {
			status = text
			update(text)
		}
	}
	for {
		conn.SetReadDeadline(time.Now().Add(8 * time.Second))
		kind, body, err := packets.read(conn)
		if err != nil {
			return err
		}
		switch kind {
		case codecMessage:
			nextFormat, nextHeader, formatErr := streamFormat(body)
			if formatErr != nil {
				return formatErr
			}
			if audio != nil && f == nextFormat && bytes.Equal(header, nextHeader) {
				continue // an identical header does not require closing the PCM
			}
			f, header = nextFormat, nextHeader
			// Codec headers outlive the reused network packet storage.
			header = append([]byte(nil), header...)
			show(f.String())
			if probe {
				return nil
			}
			closeAudio()
		case settingsMessage:
			data, _, err := takeString(body)
			if err != nil {
				return err
			}
			var settings struct {
				Muted bool `json:"muted"`
			}
			if err := json.Unmarshal(data, &settings); err != nil {
				return err
			}
			muted = settings.Muted
			if muted {
				closeAudio()
				show("Muted by Snapcast")
			} else if f.rate != 0 {
				show(f.String())
			}
		case audioMessage:
			if header == nil || muted {
				continue
			}
			if len(body) < 12 || wire.Uint32(body[8:]) != uint32(len(body)-12) {
				return errors.New("invalid audio chunk")
			}
			if audio == nil {
				audio, err = start(f, header)
				if err != nil {
					return err
				}
				if options.BufferMS > 0 {
					audio = newQueuedOutput(ctx, audio, f, options)
				}
			}
			var writeErr error
			if buffered, ok := audio.(*queuedOutput); ok {
				stamp := int64(wire.Uint32(body[:4]))*int64(time.Second) + int64(wire.Uint32(body[4:8]))*int64(time.Microsecond)
				_, writeErr = buffered.WriteAt(stamp, body[12:])
			} else {
				_, writeErr = audio.Write(body[12:])
			}
			if writeErr != nil {
				return fmt.Errorf("audio output: %w", writeErr)
			}
		case errorMessage:
			return errors.New("Snapcast refused the connection")
		}
	}
}

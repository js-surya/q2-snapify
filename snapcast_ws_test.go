package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestEncoreStreamAddress(t *testing.T) {
	for _, test := range []struct{ encore, want string }{
		{"wss://encore.example.ts.net", "wss://encore.example.ts.net/stream"},
		{"wss://encore.example.ts.net/", "wss://encore.example.ts.net/stream"},
		{"ws://192.168.1.20:8080/ws?x=1#y", "ws://192.168.1.20:8080/stream"},
		{"", ""},
		{"http://encore.local", ""},
		{"not a url", ""},
	} {
		if got := encoreStreamAddress(test.encore); got != test.want {
			t.Errorf("%q: got %q, want %q", test.encore, got, test.want)
		}
	}
}

func TestActiveServerFallsBackToEncoreStream(t *testing.T) {
	s := settings{EncoreURL: "wss://encore.example.ts.net"}
	if s.activeServer() != "wss://encore.example.ts.net/stream" {
		t.Fatal("with no Snapcast address, audio comes through Encore:", s.activeServer())
	}
	s.Server = "192.168.1.20:1704"
	if s.activeServer() != "192.168.1.20:1704" {
		t.Fatal("an explicit Snapcast address still wins:", s.activeServer())
	}
}

// Snapcast's /stream WebSocket carries the same messages as port 1704,
// one per binary frame. Encore forwards it on its own port.
func TestStreamOverWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	header := snapcastWAVHeader(44100, 32, 2)
	data := []byte{0, 1, 2, 3, 0, 4, 5, 6}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream" {
			http.NotFound(w, r)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		conn := websocket.NetConn(r.Context(), ws, websocket.MessageBinary)
		if kind, _, err := readPacket(conn); err != nil || kind != helloMessage {
			return
		}
		sendPacket(conn, codecMessage, 1, append(sized([]byte("pcm")), sized(header)...))
		sendPacket(conn, audioMessage, 2, append(make([]byte, 8), sized(data)...))
		ws.Close(websocket.StatusNormalClosure, "")
	}))
	defer server.Close()

	out := new(testOutput)
	addr := "ws" + strings.TrimPrefix(server.URL, "http") + "/stream"
	var got format
	err := (client{addr, "test"}).stream(ctx, false, func(string) {}, func(f format, h []byte) (io.WriteCloser, error) {
		got = f
		return out, nil
	})
	if got != (format{44100, 32, 2, true}) || !bytes.Equal(out.Bytes(), data) {
		t.Fatalf("WebSocket stream: format %v, audio %x, err %v", got, out.Bytes(), err)
	}
}

func TestBlankSnapcastAddressMeansThroughEncore(t *testing.T) {
	if got, err := serverAddress("  "); got != "" || err != nil {
		t.Fatal("a blank Snapcast address should clear it", got, err)
	}
	if got, err := serverAddress("192.168.1.20"); got != "192.168.1.20:1704" || err != nil {
		t.Fatal(got, err)
	}
	if _, err := serverAddress("bad host"); err == nil {
		t.Fatal("invalid addresses are still refused")
	}
}

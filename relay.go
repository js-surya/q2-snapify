package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	relayAddr = "127.0.0.1:2329"
	relayPath = "/snapcast.flac"
	queueFile = "/tmp/q2-snapify.urls"
	playFile  = "/tmp/q2-snapify.play"
	nowFile   = "/tmp/q2-snapify.now"
)

func startQ2Audio() error {
	seq := strconv.FormatInt(time.Now().UnixNano(), 10)
	const queue = "#Q2URLS/1\tstart=0\tnow=1\nhttp://" + relayAddr + relayPath + "\tSnapify\tLive audio\n"
	if err := atomicWrite(queueFile, []byte(queue)); err != nil {
		return err
	}
	return atomicWrite(playFile, []byte(seq+" "+queueFile+"\n"))
}

func q2AudioState() string {
	now, _ := os.ReadFile(nowFile)
	fields := strings.Split(string(now), "\t")
	if len(fields) != 5 {
		return ""
	}
	play, _ := os.ReadFile(playFile)
	seq, _, _ := strings.Cut(string(play), " ")
	if fields[0] != seq {
		return ""
	}
	return fields[2]
}

func audioRelay(ctx context.Context, path string) (*http.Server, error) {
	listener, err := net.Listen("tcp4", relayAddr)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+relayPath, func(w http.ResponseWriter, r *http.Request) {
		s, err := load(path)
		if err != nil || s.activeServer() == "" {
			http.Error(w, "Set a Snapcast server in Snapify", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "audio/flac")
			return
		}
		if err := relayFLAC(w, r, client{s.activeServer(), s.ID}); err != nil && r.Context().Err() == nil {
			log.Printf("Snapcast relay: %v", err)
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 4 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Snapcast relay: %v", err)
		}
	}()
	return server, nil
}

func relayFLAC(w http.ResponseWriter, r *http.Request, source client) error {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	startup := time.AfterFunc(10*time.Second, cancel)
	defer startup.Stop()
	var started bool
	controller := http.NewResponseController(w)
	output := relayOutput{w, controller}
	err := source.stream(ctx, false, func(string) {}, func(f format, header []byte) (io.WriteCloser, error) {
		if started {
			return nil, errors.New("Snapcast stream restarted")
		}
		if err := relayStart(w, f); err != nil {
			return nil, err
		}
		started = true
		startup.Stop()
		_, err := output.Write(header)
		return output, err
	})
	if !started && r.Context().Err() == nil {
		http.Error(w, "Snapcast is unavailable", http.StatusBadGateway)
	}
	return err
}

// relayStart sends the response headers for the firmware's URL player, which
// plays FLAC. Raw PCM streams need the Spotify adapter's own decoder instead.
func relayStart(w http.ResponseWriter, f format) error {
	if f.raw {
		return errors.New("PCM Snapcast streams need the Spotify adapter")
	}
	w.Header().Set("Content-Type", "audio/flac")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	w.Header().Set("Transfer-Encoding", "identity")
	return nil
}

type relayOutput struct {
	io.Writer
	controller *http.ResponseController
}

func (out relayOutput) Write(data []byte) (int, error) {
	out.controller.SetWriteDeadline(time.Now().Add(12 * time.Second))
	n, err := out.Writer.Write(data)
	if err == nil {
		err = out.controller.Flush()
	}
	return n, err
}

func (out relayOutput) Close() error { return nil }

func q2Supports(feature string) bool {
	b, _ := os.ReadFile("/tmp/q2-addon.caps")
	for _, word := range strings.Fields(string(b)) {
		if word == feature {
			return true
		}
	}
	return false
}

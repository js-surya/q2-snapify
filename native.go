package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

const nativeState = "/tmp/q2-librespot.state"
const nativeSocket = "/tmp/q2-librespot.sock"

type nativeView struct {
	Track, Title, Artist, Album, Cover, Server, ID string
	Position, Duration                             int
	Playing                                        bool
}

func appRequest(ctx context.Context, op string, args ...string) (q2spot.Reply, error) {
	return appRequestAt(ctx, appSocket, op, args...)
}

func appRequestAt(ctx context.Context, path, op string, args ...string) (q2spot.Reply, error) {
	var result q2spot.Reply
	conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", path)
	if err != nil {
		return result, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(14 * time.Second))
	request := "Q2SPOT/1\n1\t" + op
	for _, arg := range args {
		request += "\t" + q2spot.Escape(arg)
	}
	if _, err = io.WriteString(conn, request+"\n"); err != nil {
		return result, err
	}
	conn.(*net.UnixConn).CloseWrite()
	body, err := io.ReadAll(io.LimitReader(conn, 64<<10))
	if err != nil {
		return result, err
	}
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	if len(lines) < 2 || lines[0] != "Q2SPOT/1" {
		return result, errors.New("invalid Snapify reply")
	}
	header := strings.Split(lines[1], "\t")
	if len(header) != 4 {
		return result, errors.New("invalid Snapify header")
	}
	result.Status = header[1]
	result.Message, _ = q2spot.Unescape(header[2])
	result.Cursor, _ = q2spot.Unescape(header[3])
	for _, line := range lines[2:] {
		f := strings.Split(line, "\t")
		if len(f) != 6 {
			continue
		}
		for i := range f {
			f[i], _ = q2spot.Unescape(f[i])
		}
		result.Rows = append(result.Rows, q2spot.Row{Kind: f[0], URI: f[1], Title: f[2], Subtitle: f[3], Context: f[4], Position: f[5]})
	}
	if result.Status != "ok" {
		return result, errors.New(result.Message)
	}
	return result, nil
}

func writeNativeState(v nativeView, playing bool, cover bool) error {
	clean := func(s string) string { return strings.NewReplacer("\n", " ", "\r", " ").Replace(s) }
	state := "paused"
	if v.Track == "" {
		state = "none"
	} else if playing {
		state = "playing"
	}
	flag := 0
	if cover {
		flag = 1
	}
	return atomicWrite(nativeState, []byte(fmt.Sprintf("state=%s\ntrack=%s\ntitle=%s\nartist=%s\nalbum=%s\nduration=%d\nposition=%d\nat=%d\ncover=%d\n", state, clean(v.Track), clean(v.Title), clean(v.Artist), clean(v.Album), v.Duration, max(0, min(v.Position, v.Duration)), monotonicMS(), flag)))
}

func nativeBrowse(ctx context.Context, op string, args []string) q2spot.Reply {
	r, err := appRequest(ctx, "native-browse", append([]string{op}, args...)...)
	if err != nil {
		return failure(err.Error())
	}
	return r
}

func runNative(ctx context.Context) error {
	if s, err := load("/mnt/mmc/.snapify/settings.json"); err == nil && s.EncoreURL != "" {
		if !catalogInstalled() {
			return errors.New("Original Spotify browsing backend is missing")
		}
		go runCatalog(ctx)
	}

	os.Remove(nativeSocket)
	sock, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: nativeSocket, Net: "unixgram"})
	if err != nil {
		return err
	}
	defer sock.Close()
	defer os.Remove(nativeSocket)
	commands := make(chan string, 16)
	go func() {
		var b [64]byte
		for {
			sock.SetReadDeadline(time.Now().Add(time.Second))
			n, _, err := sock.ReadFromUnix(b[:])
			if err == nil {
				select {
				case commands <- string(b[:n]):
				case <-ctx.Done():
					return
				}
			}
			if ctx.Err() != nil {
				return
			}
		}
	}()
	go q2spot.Serve(ctx, "/tmp/q2-librespot.browse.sock", func(op string, args []string) q2spot.Reply { return nativeBrowse(ctx, op, args) })
	var cancelAudio context.CancelFunc
	var done <-chan error
	var view nativeView
	var covered string
	var pausedLocally bool
	stopAudio := func() {
		if cancelAudio != nil {
			cancelAudio()
			<-done
			cancelAudio = nil
			done = nil
		}
	}
	defer stopAudio()
	defer atomicWrite(nativeState, []byte("state=none\n"))
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	poll := make(chan time.Time, 1)
	poll <- time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-done:
			cancelAudio()
			cancelAudio = nil
			done = nil
			if err != nil && ctx.Err() == nil {
				fmt.Fprintln(os.Stderr, "Snapify audio:", err)
			}
			writeNativeState(view, false, covered == view.Track)
		case cmd := <-commands:
			op := ""
			switch cmd {
			case "s":
				stopAudio()
				pausedLocally = true
				writeNativeState(view, false, covered == view.Track)
				op = "pause"
			case "p":
				if cancelAudio != nil {
					stopAudio()
					pausedLocally = true
					writeNativeState(view, false, covered == view.Track)
					op = "pause"
				} else {
					pausedLocally = false
					op = "resume"
				}
			case "P":
				pausedLocally = false
				op = "resume"
			case "n":
				op = "next"
			case "b":
				op = "previous"
			default:
				if strings.HasPrefix(cmd, "S") {
					_, err := appRequest(ctx, "native-seek", strings.TrimPrefix(cmd, "S"))
					if err != nil {
						fmt.Fprintln(os.Stderr, err)
					}
				}
			}
			if op != "" {
				_, err := appRequest(ctx, "sp-control", op)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
			}
			select {
			case poll <- time.Now():
			default:
			}
		case <-ticker.C:
			select {
			case poll <- time.Now():
			default:
			}
		case <-poll:
			r, err := appRequest(ctx, "native-state")
			if err != nil || len(r.Rows) == 0 {
				stopAudio()
				writeNativeState(nativeView{}, false, false)
				continue
			}
			if err = json.Unmarshal([]byte(r.Rows[0].Context), &view); err != nil {
				continue
			}
			if !view.Playing {
				stopAudio()
				pausedLocally = false
			}
			if view.Cover != "" && covered != view.Track {
				if b, err := os.ReadFile(view.Cover); err == nil {
					if atomicWrite(nativeState+".jpg", b) == nil {
						covered = view.Track
					}
				}
			}
			active := view.Playing && !pausedLocally
			writeNativeState(view, active, covered == view.Track)
			if active && cancelAudio == nil && view.Server != "" {
				audioCtx, cancel := context.WithCancel(ctx)
				cancelAudio = cancel
				result := make(chan error, 1)
				done = result
				go func(v nativeView) {
					// The firmware observes the playing state and releases its PCM before this opens it.
					select {
					case <-time.After(650 * time.Millisecond):
					case <-audioCtx.Done():
						result <- audioCtx.Err()
						return
					}
					result <- (client{v.Server, v.ID}).stream(audioCtx, false, func(string) {}, func(f format, header []byte) (io.WriteCloser, error) {
						if b, _ := os.ReadFile("/tmp/q2-librespot.out"); len(strings.Fields(string(b))) > 0 {
							return nil, errors.New("Select wired headphones for this test build")
						}
						return openAudio(audioCtx, "plughw:0,0", f, header)
					})
				}(view)
			}
		}
	}
}

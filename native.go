package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

const nativeState = "/tmp/q2-librespot.state"
const nativeSocket = "/tmp/q2-librespot.sock"

type nativeView struct {
	Track, Title, Artist, Album, Cover, Server, ID string
	Position, Duration                             int
	Playing                                        bool
	Local                                          bool
	Audio                                          playbackOptions
	AutoFallback                                   bool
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

// stopsAudioFor reports the adapter commands that stop the audio pipeline.
// Next and previous keep it: the new track arrives on the same stream, as when
// the phone changes track, and starting a new decoder can take seconds.
// Play/pause ("p") stops it only while playing, so it is handled on its own.
func stopsAudioFor(cmd string) bool {
	return cmd == "s" || strings.HasPrefix(cmd, "S")
}

// pauseStopsAudio reports when a paused or local view should stop the stream.
// Spotify reports a pause for a moment while it restarts a track (previous),
// so a remote pause stops audio only once it has lasted; the Q2's own pause
// key stops it at once in the command handler.
func pauseStopsAudio(v nativeView, pausedSince, now time.Time) bool {
	if v.Local {
		return true
	}
	return !v.Playing && !pausedSince.IsZero() && now.Sub(pausedSince) >= 1500*time.Millisecond
}

func runNative(ctx context.Context) error {
	// Claim ownership before unlinking any sockets or starting a catalog child.
	// Firmware may reopen Spotify while an earlier launch is still running.
	lock, err := os.OpenFile("/tmp/q2-snapify-native.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil
		}
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	if !catalogInstalled() {
		return errors.New("Original Spotify browsing backend is missing")
	}
	if transport, err := caTransport("/mnt/mmc/.snapify"); err == nil {
		snapcastHTTP = &http.Client{Transport: transport}
	}
	os.Remove(nativeSocket)
	sock, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: nativeSocket, Net: "unixgram"})
	if err != nil {
		return err
	}
	defer sock.Close()
	defer os.Remove(nativeSocket)
	if err := atomicWrite("/tmp/q2-librespot", []byte(strconv.Itoa(os.Getpid())+"\n")); err != nil {
		return err
	}
	defer os.Remove("/tmp/q2-librespot")
	go runCatalog(ctx)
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
	var currentOutput audioRoute
	var currentServer, currentID string
	var depthTrack string
	var pausedSince time.Time
	var outputProblem string
	var reportMu sync.Mutex
	var report streamReport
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
				var network *net.OpError
				if view.AutoFallback && (errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
					_, _ = appRequest(ctx, "native-fallback", trackURI(view.Track), strconv.Itoa(view.Position))
				}
			}
			writeNativeState(view, false, covered == view.Track)
		case cmd := <-commands:
			if localBackend() {
				stopAudio()
				if err := localControl(cmd); err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
				continue
			}
			op := ""
			if stopsAudioFor(cmd) {
				stopAudio()
			}
			switch cmd {
			case "s":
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
				if view.AutoFallback && !view.Local && view.Playing && view.Track != "" {
					_, _ = appRequest(ctx, "native-fallback", trackURI(view.Track), strconv.Itoa(view.Position))
				}
				writeNativeState(nativeView{}, false, false)
				continue
			}
			if err = json.Unmarshal([]byte(r.Rows[0].Context), &view); err != nil {
				continue
			}
			if view.Playing {
				pausedSince = time.Time{}
			} else if pausedSince.IsZero() {
				pausedSince = time.Now()
			}
			if pauseStopsAudio(view, pausedSince, time.Now()) {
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
			route, routeErr := readAudioRoute(nativeOutputPath)
			route.options = view.Audio.normalized()
			if routeErr != nil {
				stopAudio()
				if outputProblem != routeErr.Error() {
					fmt.Fprintln(os.Stderr, "Snapify output:", routeErr)
					outputProblem = routeErr.Error()
				}
				writeNativeState(view, false, covered == view.Track)
				continue
			}
			outputProblem = ""
			if cancelAudio != nil && (!route.sameDestination(currentOutput) || view.Server != currentServer || view.ID != currentID) {
				stopAudio()
			}
			if view.Track != depthTrack {
				receivedDepth.reset()
				depthTrack = view.Track
			}
			rendered := view
			if active && !view.Local {
				reportMu.Lock()
				latency := report.DelayMS
				if report.Chunks == 0 {
					latency = route.options.BufferMS
				}
				withDepth := report
				withDepth.Depth = receivedDepth.label()
				telemetry, _ := json.Marshal(withDepth)
				reportMu.Unlock()
				rendered.Position = max(0, min(view.Duration, view.Position-latency-route.options.SyncOffsetMS))
				if atomicWrite("/tmp/q2-snapify.audio.json", telemetry) == nil {
					os.Chmod("/tmp/q2-snapify.audio.json", 0644) // playback format/timing only
				}
			}
			writeNativeState(rendered, active, covered == view.Track)
			if active && !view.Local && cancelAudio == nil && view.Server != "" {
				currentOutput = route
				currentServer, currentID = view.Server, view.ID
				reportMu.Lock()
				report = streamReport{}
				reportMu.Unlock()
				audioCtx, cancel := context.WithCancel(ctx)
				cancelAudio = cancel
				result := make(chan error, 1)
				done = result
				go func(v nativeView, route audioRoute) {
					// The firmware observes the playing state and releases its PCM before this opens it.
					select {
					case <-time.After(650 * time.Millisecond):
					case <-audioCtx.Done():
						result <- audioCtx.Err()
						return
					}
					result <- (client{v.Server, v.ID}).streamWithOptions(audioCtx, false, func(string) {}, func(f format, header []byte) (io.WriteCloser, error) {
						selected, err := readAudioRoute(nativeOutputPath)
						if err != nil {
							return nil, err
						}
						selected.options = route.options
						if !route.sameDestination(selected) {
							return nil, errors.New("audio output changed while starting playback")
						}
						out, err := openAudio(audioCtx, selected, f, header)
						if err == nil && f.raw && f.bits == 32 {
							out = checkedOutput{out, &receivedDepth}
						}
						return out, err
					}, streamOptions{BufferMS: route.options.BufferMS, Report: func(r streamReport) { reportMu.Lock(); report = r; reportMu.Unlock() }})
				}(view, route)
			}
		}
	}
}

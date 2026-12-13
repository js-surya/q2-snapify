package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

const appSocket = "/tmp/q2-snapify.browse.sock"

type settings struct {
	EncoreURL       string          `json:"encore_url,omitempty"`
	Server          string          `json:"server"`
	ID              string          `json:"id"`
	SpotifyID       string          `json:"spotify_client_id,omitempty"`
	SpotifyRedirect string          `json:"spotify_redirect,omitempty"`
	SpotifyDevice   string          `json:"spotify_device,omitempty"`
	FallbackLocal   bool            `json:"fallback_local,omitempty"`
	Audio           playbackOptions `json:"audio,omitempty"`
	Server16        string          `json:"server_16,omitempty"`
	Stream16        bool            `json:"stream_16,omitempty"`
}

// serverAddress is the Primary Snapcast server field: blank means audio
// through Encore's /stream.
func serverAddress(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	return address(s)
}

func address(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " /\\@?#\t\r\n") {
		return "", errors.New("enter a Snapcast host or host:port")
	}
	if !strings.Contains(s, ":") || net.ParseIP(s) != nil {
		return net.JoinHostPort(s, "1704"), nil
	}
	host, port, err := net.SplitHostPort(s)
	n, numberErr := strconv.Atoi(port)
	if err != nil || numberErr != nil || host == "" || n < 1 || n > 65535 {
		return "", errors.New("enter a Snapcast host or host:port")
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), nil
}

func atomicWrite(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".snapify-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func load(path string) (settings, error) {
	var s settings
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return s, err
	}
	s.ID = "snapify-" + hex.EncodeToString(id[:])
	return s, save(path, s)
}

func save(path string, s settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(b, '\n'))
}

func serve(ctx context.Context, path string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	relay, relayErr := audioRelay(ctx, path)
	if relayErr == nil {
		defer relay.Close()
	} else {
		log.Printf("Snapcast relay: %v", relayErr)
	}
	var mu sync.Mutex
	var audioMu sync.Mutex
	var audioRequested time.Time
	startAudio := func() error {
		if _, err := os.Stat("/mnt/mmc/.spotify/snapify-adapter"); err == nil {
			control, err := net.DialTimeout("unixgram", nativeSocket, time.Second)
			if err != nil {
				return errors.New("Open Streaming → Spotify once to start native playback")
			}
			control.Close()
			return nil
		}
		if !q2Supports("urls") {
			return errors.New("This Q2 firmware needs URL queue support")
		}
		if relayErr != nil {
			return errors.New("Snapify could not start its audio relay")
		}
		audioMu.Lock()
		defer audioMu.Unlock()
		if q2AudioState() == "playing" || time.Since(audioRequested) < 2*time.Second {
			return nil
		}
		if err := startQ2Audio(); err != nil {
			return err
		}
		audioRequested = time.Now()
		return nil
	}
	spotify, err := newSpotifyClient(filepath.Dir(path))
	if err != nil {
		return err
	}
	snapcastHTTP = &http.Client{Transport: spotify.http.Transport}
	spotify.art, _ = newArtwork(ctx, spotify.http)
	nativeArt, _ := newArtwork(ctx, spotify.http)
	encore := new(encoreClient)
	go encore.run(ctx, spotify.http, path)
	pairing := &spotifyPairing{client: spotify}
	defer pairing.stop()
	phone := new(phoneSetup)
	defer phone.close()
	return q2spot.Serve(ctx, appSocket, func(op string, args []string) q2spot.Reply {
		fail := func(err error) q2spot.Reply {
			return q2spot.Reply{Status: "error", Message: err.Error()}
		}
		mu.Lock()
		s, err := load(path)
		if err != nil {
			mu.Unlock()
			return fail(err)
		}
		if op == "encore-url" || op == "encore-token" || op == "server" || op == "server-16" || op == "sp-client" || op == "sp-callback" || op == "sp-device" {
			defer mu.Unlock()
			if len(args) != 1 {
				return failure("Enter a value")
			}
			value := strings.TrimSpace(args[0])
			switch op {
			case "encore-token":
				if value == "" {
					return failure("Enter the Encore control token")
				}
				if err := saveEncoreToken(value); err != nil {
					return fail(err)
				}
			case "encore-url":
				if value != "" {
					if err := validEncoreURL(value); err != nil {
						return fail(err)
					}
				}
				s.EncoreURL = value
			case "server":
				s.Server, err = serverAddress(value)
			case "server-16":
				if value == "" {
					s.Server16 = ""
					s.Stream16 = false
				} else {
					s.Server16, err = address(value)
				}
			case "sp-client":
				switch {
				case !clientID(value):
					return failure("Enter the Spotify app's 32-character client ID")
				case pairing.active():
					return failure("Cancel the current sign-in first")
				case value != s.SpotifyID && spotify.signedIn(s.SpotifyID):
					return failure("Sign out before changing the client ID")
				}
				if value != s.SpotifyID {
					s.SpotifyDevice = ""
				}
				s.SpotifyID = value
			case "sp-callback":
				if pairing.active() {
					return failure("Cancel the current sign-in first")
				}
				if _, err := redirectURL(value); err != nil {
					return fail(err)
				}
				s.SpotifyRedirect = value
			case "sp-device":
				if !opaqueID(value) {
					return failure("Invalid Spotify device")
				}
				s.SpotifyDevice = value
			}
			if err == nil {
				err = save(path, s)
			}
			if err != nil {
				return fail(err)
			}
			if op == "encore-url" || op == "encore-token" {
				encore.reconnect()
			}
			return reply()
		}
		mu.Unlock()
		if op == "native-fallback" {
			if !fallbackAllowed(s) || len(args) != 2 || !spotifyURI(args[0]) || !digits(args[1]) {
				return failure("Automatic local fallback is unavailable")
			}
			cached := downloadedTrack(ctx, args[0])
			if err := useLocalFallback(); err != nil {
				return fail(err)
			}
			operation := "play"
			if cached {
				operation = "playdownload"
			}
			r := localBrowse(ctx, operation, []string{args[0]})
			if r.Status != "ok" {
				return r
			}
			until := time.Now().Add(3 * time.Second)
			for time.Now().Before(until) && ctx.Err() == nil {
				raw, _ := os.ReadFile(catalogStatePath)
				v := catalogView(raw, monotonicMS())
				if v.Playing && v.Track != "" {
					_ = localControl("S" + args[1])
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			return reply()
		}
		if op == "setup-phone" {
			pairing.stop()
			err := phone.start(ctx, func(endpoint, token, server string) error {
				mu.Lock()
				defer mu.Unlock()
				current, err := load(path)
				if err != nil {
					return err
				}
				if err := saveEncoreToken(token); err != nil {
					return err
				}
				current.EncoreURL, current.Server = endpoint, server
				if err := save(path, current); err != nil {
					return err
				}
				encore.reconnect()
				return nil
			})
			if err != nil {
				return fail(err)
			}
			return reply()
		}
		if op == "setup-phone-cancel" {
			phone.close()
			return reply()
		}
		if op == "sp-in" {
			phone.close()
		}
		if op == "native-browse" {
			if len(args) == 0 {
				return failure("Missing Spotify operation")
			}
			if args[0] == "album" && len(args) > 1 && strings.HasPrefix(args[1], "snapify:backend") {
				if mode := consumeBackendAction(args[1]); mode != "" {
					if err := switchBackend(ctx, mode, s, encore); err != nil {
						return fail(err)
					}
				}
				return playbackBackendRows()
			}
			if localBackend() {
				r := localBrowse(ctx, args[0], args[1:])
				if args[0] == "settings" {
					r = addBackendRow(r)
				}
				return r
			}
			if s.EncoreURL != "" {
				r := encoreBrowse(ctx, encore, s, args[0], args[1:])
				if args[0] == "settings" {
					r = addBackendRow(r)
				}
				return r
			}
			return nativeAPI(ctx, spotify, s, args[0], args[1:])
		}
		if s.EncoreURL != "" && op == "sp-control" {
			if len(args) != 1 {
				return failure("Missing control")
			}
			if err := encore.control(ctx, args[0]); err != nil {
				return fail(err)
			}
			return reply()
		}
		if s.EncoreURL != "" && op == "native-seek" {
			if len(args) != 1 || !digits(args[0]) {
				return failure("Invalid seek")
			}
			n, err := strconv.Atoi(args[0])
			if err != nil {
				return fail(err)
			}
			if err := encore.command(ctx, "seek", map[string]any{"position_ms": n}); err != nil {
				return fail(err)
			}
			return reply()
		}
		if op == "native-state" {
			if localBackend() {
				raw, err := os.ReadFile(catalogStatePath)
				if err != nil {
					return fail(errors.New("Local Spotify is starting"))
				}
				v := catalogView(raw, monotonicMS())
				v.Audio = s.Audio.normalized()
				v.AutoFallback = fallbackAllowed(s)
				b, _ := json.Marshal(v)
				return reply(q2spot.Row{Kind: "info", Context: string(b)})
			}
			if s.EncoreURL != "" {
				v, err := encore.snapshot(s, nativeArt)
				if err != nil {
					return fail(err)
				}
				v.Audio = s.Audio.normalized()
				v.AutoFallback = fallbackAllowed(s)
				b, _ := json.Marshal(v)
				return reply(q2spot.Row{Kind: "info", Context: string(b)})
			}
			state, _, err := spotify.now(ctx, s)
			if err != nil {
				return fail(err)
			}
			v := nativeView{Server: s.activeServer(), ID: s.ID}
			if state.Item != nil && state.Device.ID == s.SpotifyDevice {
				i := *state.Item
				v.Track = i.ID
				if v.Track == "" {
					v.Track = strings.TrimPrefix(i.URI, "spotify:track:")
				}
				v.Title = i.Name
				v.Artist = i.artist()
				v.Album = i.Album.Name
				v.Duration = i.Duration
				v.Position = state.Progress
				v.Playing = state.IsPlaying
				if nativeArt != nil {
					row := q2spot.Row{URI: "native-cover", Context: i.URI}
					v.Cover, _ = nativeArt.get(nativeCoverKey(row), i.cover(300), 300)
				}
			}
			b, _ := json.Marshal(v)
			return reply(q2spot.Row{Kind: "info", Context: string(b)})
		}
		if op == "native-seek" {
			if len(args) != 1 || !digits(args[0]) {
				return failure("Invalid seek")
			}
			_, err := spotify.call(ctx, s.SpotifyID, "PUT", "/me/player/seek", url.Values{"device_id": {s.SpotifyDevice}, "position_ms": {args[0]}}, nil, nil)
			if err != nil {
				return fail(err)
			}
			return reply()
		}
		if r, handled := spotifyPageReply(ctx, spotify, pairing, s, op, args, startAudio); handled {
			return r
		}
		switch op {
		case "maintenance":
			return reply(action("diagnose", "Test connection and save diagnostics", ""), action("reapply", "Re-apply Spotify adapter", ""))
		case "diagnose":
			return diagnose(ctx, s, encore)
		case "reapply":
			if err := reapplyAdapter(ctx, "/mnt/mmc"); err != nil {
				return fail(err)
			}
			return q2spot.Reply{Status: "ok", Message: "Adapter restored. App Store replacements take effect next Spotify start."}
		case "backend":
			if len(args) != 1 || (args[0] != "local" && args[0] != "encore") {
				return failure("Choose Local or Encore")
			}
			if err := switchBackend(ctx, args[0], s, encore); err != nil {
				return fail(err)
			}
			return q2spot.Reply{Status: "ok", Message: "Switching playback backend"}
		case "backend-menu":
			fallback := "off"
			if s.FallbackLocal {
				fallback = "on"
			}
			if localRefused() {
				return reply(info("Active backend", backendDisplayName()),
					info("Spotify refused local playback", "This account plays through Encore only"),
					action("backend", "Local Spotify", "local"), action("backend", "Encore / Soloist", "encore"),
					action("refusal-check", "Check Local Spotify again", ""))
			}
			return reply(info("Active backend", backendDisplayName()), action("backend", "Local Spotify", "local"), action("backend", "Encore / Soloist", "encore"), action("fallback-toggle", "Auto local fallback: "+fallback, ""))
		case "refusal-check":
			clearRefused()
			return q2spot.Reply{Status: "ok", Message: "Play a song with Local Spotify to check"}
		case "fallback-toggle":
			if localRefused() {
				return failure("Spotify refused local playback for this account")
			}
			s.FallbackLocal = !s.FallbackLocal
			if err := save(path, s); err != nil {
				return fail(err)
			}
			return reply()
		case "listen":
			if s.activeServer() == "" {
				return failure("Set a Snapcast server")
			}
			if err := startAudio(); err != nil {
				return fail(err)
			}
			return reply()
		case "test":
			c := client{s.activeServer(), s.ID + "-probe"}
			var status string
			testCtx, cancel := context.WithTimeout(ctx, 9*time.Second)
			defer cancel()
			if err := c.stream(testCtx, true, func(v string) { status = v }, nil); err != nil {
				return fail(err)
			}
			return q2spot.Reply{Status: "ok", Message: "Connected. " + status}
		case "stop":
			time.AfterFunc(250*time.Millisecond, cancel)
			return q2spot.Reply{Status: "ok"}
		case "menu":
			setupRows := []q2spot.Row{action("setup-phone", "Set up from your phone", "")}
			if phone.active() {
				setupRows = []q2spot.Row{{Kind: "remote", Title: "Scan to configure Encore"}, action("setup-phone-cancel", "Cancel phone setup", "")}
			}
			if s.EncoreURL != "" {
				return q2spot.Reply{Status: "ok", Message: "refresh", Rows: append(setupRows, []q2spot.Row{
					info("Encore", encore.status()),
					list("backend-menu", "Playback backend", "", ""),
					q2spot.Row{Kind: "field", URI: "encore-url", Title: "Encore WebSocket", Subtitle: s.EncoreURL, Position: s.EncoreURL},
					q2spot.Row{Kind: "field", URI: "encore-token", Title: "Encore control token", Subtitle: "Stored in Vault"},
					list("audio", "Snapcast connection", "", ""),
					list("maintenance", "Maintenance", "", ""),
				}...)}
			}
			return reply(append(setupRows, []q2spot.Row{
				info("Playback and browsing", "Open Streaming → Spotify"),
				list("backend-menu", "Playback backend", "", ""),
				q2spot.Row{Kind: "field", URI: "encore-url", Title: "Encore WebSocket", Position: s.EncoreURL},
				q2spot.Row{Kind: "field", URI: "encore-token", Title: "Encore control token", Subtitle: "Stored in Vault"},
				list("sp-devices", "Spotify Connect device", "", ""),
				list("sp-settings", "Spotify sign-in", "", ""),
				list("audio", "Snapcast connection", "", ""),
				list("maintenance", "Maintenance", "", ""),
			}...)...)

		case "audio":
			label := s.activeServer()
			if label == "" {
				label = "Set server address"
			}
			primary := s.Server
			if primary == "" {
				primary = "Blank: audio through Encore"
			}
			rows := []q2spot.Row{{Kind: "field", URI: "server", Title: "Primary Snapcast server", Subtitle: primary, Position: s.Server},
				{Kind: "field", URI: "server-16", Title: "16-bit server (optional)", Subtitle: s.Server16, Position: s.Server16}, info("Active stream", label)}
			rows = append(rows, list("audio-options", "Playback preferences", "", ""))
			if s.activeServer() != "" {
				rows = append(rows, action("test", "Test connection", ""))
			}
			return reply(rows...)
		case "audio-options":
			p := s.Audio.normalized()
			depth := "Source bit depth"
			if p.OutputBits == 16 {
				depth = "16-bit output"
			}
			network := "Primary stream"
			if s.Stream16 {
				network = "16-bit stream"
			}
			rows := bitPerfectRows(p, recentDepth())
			return reply(append(rows, info("Network stream", network), action("stream-depth", "Use primary stream", "primary"), action("stream-depth", "Use 16-bit server stream", "16"), info("Network buffer", fmt.Sprintf("%d ms", p.BufferMS)),
				action("buffer", "Low latency · 150 ms", "150"), action("buffer", "Balanced · 350 ms", "350"), action("buffer", "High stability · 800 ms", "800"),
				info("Wired output", depth), action("depth", "Preserve source bit depth", "0"), action("depth", "Use 16-bit output", "16"),
				info("Headroom", fmt.Sprintf("%d dB", p.TrimDB)), action("trim", "No digital trim", "0"), action("trim", "Headroom · -3 dB", "-3"), action("trim", "Headroom · -6 dB", "-6"),
				q2spot.Row{Kind: "field", URI: "sync-offset", Title: "Extra sync delay (ms)", Position: strconv.Itoa(p.SyncOffsetMS)})...)
		case "spotify-volume":
			if len(args) != 1 {
				return failure("Choose how Spotify volume works")
			}
			if err := setSpotifyVolume(&s, args[0]); err != nil {
				return fail(err)
			}
			if err := save(path, s); err != nil {
				return fail(err)
			}
			return reply()
		case "buffer", "depth", "trim", "sync-offset":
			if len(args) != 1 {
				return failure("Choose a playback preference")
			}
			n, err := strconv.Atoi(args[0])
			valid := err == nil && ((op == "buffer" && (n == 150 || n == 350 || n == 800)) ||
				(op == "depth" && (n == 0 || n == 16)) || (op == "trim" && (n == 0 || n == -3 || n == -6)) || (op == "sync-offset" && n >= -1000 && n <= 3000))
			if !valid {
				return failure("Invalid playback preference")
			}
			switch op {
			case "buffer":
				s.Audio.BufferMS = n
			case "depth":
				s.Audio.OutputBits = n
			case "trim":
				s.Audio.TrimDB = n
			case "sync-offset":
				s.Audio.SyncOffsetMS = n
			}
			if err := save(path, s); err != nil {
				return fail(err)
			}
			return reply()
		case "stream-depth":
			if len(args) != 1 || (args[0] != "primary" && args[0] != "16") {
				return failure("Choose a stream")
			}
			if args[0] == "16" && s.Server16 == "" {
				return failure("Configure the optional 16-bit server address first")
			}
			s.Stream16 = args[0] == "16"
			if err := save(path, s); err != nil {
				return fail(err)
			}
			return reply()

		default:
			return q2spot.Reply{Status: "unsupported", Message: "Action unavailable"}
		}
	})
}

func run(ctx context.Context) error {
	if len(os.Args) > 1 && os.Args[1] == "--spotify-adapter" {
		return runNative(ctx)
	}
	if len(os.Args) == 3 && os.Args[1] == "--probe" {
		addr, err := address(os.Args[2])
		if err != nil {
			return err
		}
		probeCtx, cancel := context.WithTimeout(ctx, 9*time.Second)
		defer cancel()
		return (client{addr, "q2-snapify-probe"}).stream(probeCtx, true, func(s string) { fmt.Println(s) }, nil)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return serve(ctx, filepath.Join(filepath.Dir(exe), "settings.json"))
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

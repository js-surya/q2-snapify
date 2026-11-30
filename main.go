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
	EncoreURL       string `json:"encore_url,omitempty"`
	Server          string `json:"server"`
	ID              string `json:"id"`
	SpotifyID       string `json:"spotify_client_id,omitempty"`
	SpotifyRedirect string `json:"spotify_redirect,omitempty"`
	SpotifyDevice   string `json:"spotify_device,omitempty"`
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
	spotify.art, _ = newArtwork(ctx, spotify.http)
	nativeArt, _ := newArtwork(ctx, spotify.http)
	encore := new(encoreClient)
	go encore.run(ctx, spotify.http, path)
	pairing := &spotifyPairing{client: spotify}
	defer pairing.stop()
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
		if op == "encore-url" || op == "encore-token" || op == "server" || op == "sp-client" || op == "sp-callback" || op == "sp-device" {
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
				s.Server, err = address(value)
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
		if op == "native-browse" {
			if len(args) == 0 {
				return failure("Missing Spotify operation")
			}
			if s.EncoreURL != "" {
				return encore.browse(ctx, args[0], args[1:])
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
			if s.EncoreURL != "" {
				v, err := encore.snapshot(s, nativeArt)
				if err != nil {
					return fail(err)
				}
				b, _ := json.Marshal(v)
				return reply(q2spot.Row{Kind: "info", Context: string(b)})
			}
			state, _, err := spotify.now(ctx, s)
			if err != nil {
				return fail(err)
			}
			v := nativeView{Server: s.Server, ID: s.ID}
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
		case "backend":
			if len(args) != 1 || (args[0] != "local" && args[0] != "encore") {
				return failure("Choose Local or Encore")
			}
			mode := "/mnt/mmc/.snapify/encore-enabled"
			if args[0] == "encore" {
				if s.EncoreURL == "" {
					return failure("Set an Encore WebSocket address first")
				}
				if err := atomicWrite(mode, []byte("encore\n")); err != nil {
					return fail(err)
				}
			} else if err := os.Remove(mode); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fail(err)
			}
			return q2spot.Reply{Status: "ok", Message: "Restart Streaming Services, then reopen Spotify"}
		case "backend-menu":
			return reply(action("backend", "Local Spotify", "local"), action("backend", "Encore / Soloist", "encore"))
		case "listen":
			if s.Server == "" {
				return failure("Set a Snapcast server")
			}
			if err := startAudio(); err != nil {
				return fail(err)
			}
			return reply()
		case "test":
			c := client{s.Server, s.ID + "-probe"}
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
			if s.EncoreURL != "" {
				return q2spot.Reply{Status: "ok", Message: "refresh", Rows: []q2spot.Row{
					info("Encore", encore.status()),
					list("backend-menu", "Playback backend", "", ""),
					q2spot.Row{Kind: "field", URI: "encore-url", Title: "Encore WebSocket", Subtitle: s.EncoreURL, Position: s.EncoreURL},
					q2spot.Row{Kind: "field", URI: "encore-token", Title: "Encore control token", Subtitle: "Stored in Vault"},
					list("audio", "Snapcast connection", "", ""),
				}}
			}
			return reply(
				info("Playback and browsing", "Open Streaming → Spotify"),
				list("backend-menu", "Playback backend", "", ""),
				q2spot.Row{Kind: "field", URI: "encore-url", Title: "Encore WebSocket", Position: s.EncoreURL},
				q2spot.Row{Kind: "field", URI: "encore-token", Title: "Encore control token", Subtitle: "Stored in Vault"},
				list("sp-devices", "Spotify Connect device", "", ""),
				list("sp-settings", "Spotify sign-in", "", ""),
				list("audio", "Snapcast connection", "", ""),
			)

		case "audio":
			label := s.Server
			if label == "" {
				label = "Set server address"
			}
			rows := []q2spot.Row{{Kind: "field", URI: "server", Title: "Snapcast server", Subtitle: label, Position: s.Server}}
			if s.Server != "" {
				rows = append(rows, action("test", "Test connection", ""))
			}
			return reply(rows...)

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

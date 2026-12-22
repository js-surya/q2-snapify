package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"github.com/coder/websocket"
	"github.com/js-surya/q2-snapify/internal/q2spot"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const catalogSocket = "/tmp/q2-catalog.browse.sock"

type soloEntity struct {
	URI         string
	Decorations struct {
		Identity struct{ Name string }
		Parent   struct{ Entity *soloEntity }
		Creators []struct{ Entity *soloEntity }
		Playback struct {
			Duration int `json:"duration_ms"`
		}
		Visual struct{ Cover []struct{ URL, Size string } } `json:"visual_identity"`
	}
}

func (i soloEntity) track() spotifyItem {
	v := spotifyItem{URI: i.URI, ID: strings.TrimPrefix(i.URI, "spotify:track:"), Name: i.Decorations.Identity.Name, Duration: i.Decorations.Playback.Duration}
	if p := i.Decorations.Parent.Entity; p != nil {
		v.Album.Name = p.Decorations.Identity.Name
	}
	for _, c := range i.Decorations.Creators {
		if c.Entity != nil {
			v.Artists = append(v.Artists, struct{ Name string }{c.Entity.Decorations.Identity.Name})
		}
	}
	for _, a := range i.Decorations.Visual.Cover {
		size := 300
		if a.Size == "small" {
			size = 64
		}
		if a.Size == "xlarge" {
			size = 640
		}
		v.Images = append(v.Images, spotifyImage{a.URL, size})
	}
	return v
}

type soloEvent struct {
	Type, Status string
	IsActive     *bool `json:"is_active"`
	Volume       *int  `json:"volume"`
	Item         *soloEntity
	Context      *soloEntity
	Position     *struct {
		MS        float64 `json:"position_ms"`
		Timestamp float64 `json:"timestamp_ms"`
		Speed     float64
	}
	Options *struct {
		Shuffle bool
		Repeat  string
	}
	Upcoming []struct{ Item soloEntity }
}
type encoreClient struct {
	mu                      sync.Mutex
	conn                    *websocket.Conn
	item                    spotifyItem
	position, speed         float64
	at                      time.Time
	playing, ready, shuffle bool
	repeat                  string
	problem                 string
	graceUntil              time.Time
	logged                  string
	queue                   []soloEntity
	contextURI              string
	active                  bool
	playMu                  sync.Mutex
	web                     *webBrowser  // browses while webOn
	shuffleTurn             atomic.Int64 // counts plays and shuffle presses, so an older keepShuffle stops
}

func (e *encoreClient) positionNow(now time.Time) int {
	return max(0, min(e.item.Duration, int(e.position+now.Sub(e.at).Seconds()*1000*e.speed)))
}
func (e *encoreClient) apply(event soloEvent, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if event.IsActive != nil {
		e.active = *event.IsActive
	}
	if event.Item != nil {
		e.item = event.Item.track()
	}
	if event.Context != nil {
		e.contextURI = event.Context.URI
	}
	if event.Status != "" {
		e.position = float64(e.positionNow(now))
		e.at = now
		e.playing = event.Status == "playing"
		e.speed = 0
		if e.playing {
			e.speed = 1
		}
	}
	if p := event.Position; p != nil {
		elapsed := max(0, min(5000, now.UnixMilli()-int64(p.Timestamp)))
		e.position = p.MS + float64(elapsed)*p.Speed
		e.at = now
		e.speed = p.Speed
	}
	if event.Options != nil {
		e.shuffle = event.Options.Shuffle
		e.repeat = event.Options.Repeat
	}
	if event.Type == "queue_changed" {
		e.queue = nil
		for _, row := range event.Upcoming {
			e.queue = append(e.queue, row.Item)
		}
	}
	if event.Type == "playback_state" {
		e.ready = true
	}
	if event.IsActive != nil && !*event.IsActive {
		e.playing, e.speed = false, 0
	}
}
func encoreToken() (string, error) {
	token, _, err := encoreTokens.read()
	return token, err
}

func saveEncoreToken(token string) error { return encoreTokens.save(token) }

// encoreStartupGrace hides network problems just after start: at boot Wi-Fi and
// Tailscale DNS come up after Snapify, and the first dials fail on their own.
const encoreStartupGrace = 45 * time.Second

const (
	problemUnreachable = "Cannot reach Encore. Check Wi-Fi and Tailscale."
	problemDNS         = "Cannot resolve the Encore host. Check its address and Tailscale DNS."
)

func networkProblem(problem string) bool {
	return problem == problemUnreachable || problem == problemDNS
}

func (e *encoreClient) setConnectionProblem(problem string) {
	e.mu.Lock()
	e.problem = problem
	quiet := networkProblem(problem) && time.Now().Before(e.graceUntil)
	show := problem != e.logged && !quiet
	if show || problem == "" {
		e.logged = problem
	}
	e.mu.Unlock()
	if show && problem != "" {
		log.Print(problem)
	}
}

func (e *encoreClient) status() string { return e.statusAt(time.Now()) }

func (e *encoreClient) statusAt(now time.Time) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.conn != nil {
		if e.ready {
			return "Connected"
		}
		return "Connected; waiting for Soloist"
	}
	if e.problem != "" && !(networkProblem(e.problem) && now.Before(e.graceUntil)) {
		return e.problem
	}
	return "Connecting to Encore"
}

func (e *encoreClient) reconnect() {
	e.mu.Lock()
	conn := e.conn
	e.mu.Unlock()
	if conn != nil {
		conn.CloseNow()
	}
}

func encoreHeartbeat(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				conn.CloseNow()
				return
			}
		}
	}
}

func (e *encoreClient) run(ctx context.Context, httpClient *http.Client, path string) {
	// The handshake has its own deadline. Streaming uses reads and heartbeat pings.
	streamHTTP := *httpClient
	streamHTTP.Timeout = 0
	for ctx.Err() == nil {
		s, err := load(path)
		token, tokenErr := encoreToken()
		switch {
		case err != nil:
			e.setConnectionProblem("Could not read Encore settings")
		case s.EncoreURL == "":
			e.setConnectionProblem("Set the Encore WebSocket address")
		case tokenErr != nil:
			e.setConnectionProblem(tokenErr.Error())
		default:
			dialCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			conn, response, err := websocket.Dial(dialCtx, s.EncoreURL, &websocket.DialOptions{HTTPClient: &streamHTTP, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
			cancel()
			if err != nil {
				problem := problemUnreachable
				if response != nil && (response.StatusCode == 401 || response.StatusCode == 403) {
					problem = "Encore rejected the control token. Update it in Snapify → Settings → Server."
				} else {
					var dns *net.DNSError
					var tlsErr *tls.CertificateVerificationError
					var unknownCA x509.UnknownAuthorityError
					if errors.As(err, &dns) {
						problem = problemDNS
					} else if errors.As(err, &tlsErr) || errors.As(err, &unknownCA) {
						problem = "Encore HTTPS certificate verification failed. Check the Q2 clock and server certificate."
					}
				}
				e.setConnectionProblem(problem)
			} else {
				conn.SetReadLimit(1 << 20)
				e.mu.Lock()
				e.conn = conn
				e.ready = false
				e.active = false
				e.mu.Unlock()
				e.setConnectionProblem("")
				heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
				go encoreHeartbeat(heartbeatCtx, conn)
				e.command(ctx, "get_state", nil)
				e.command(ctx, "get_queue", nil)
				for ctx.Err() == nil {
					_, b, readErr := conn.Read(ctx)
					if readErr != nil {
						break
					}
					var event soloEvent
					if json.Unmarshal(b, &event) == nil {
						e.apply(event, time.Now())
						if event.Volume != nil {
							if current, err := load(path); err == nil && volumeNeedsReset(event, current.Audio) {
								e.command(ctx, "set_volume", map[string]any{"volume": 100})
							}
						}
					}
				}
				stopHeartbeat()
				conn.CloseNow()
				if ctx.Err() == nil {
					e.setConnectionProblem("Encore connection lost. Reconnecting…")
				}
			}
		}
		e.mu.Lock()
		e.conn = nil
		e.ready = false
		e.playing = false
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
func (e *encoreClient) command(ctx context.Context, name string, fields map[string]any) error {
	e.mu.Lock()
	conn := e.conn
	active := e.active
	e.mu.Unlock()
	if conn == nil {
		return errors.New(e.status())
	}
	// Soloist can accept Play while inactive without taking over the audio.
	// Browsing through another Connect client may have changed the active device.
	if name == "play" && !active {
		if err := e.command(ctx, "activate", nil); err != nil {
			return err
		}
	}
	if fields == nil {
		fields = map[string]any{}
	}
	fields["type"] = "command"
	fields["command"] = name
	b, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if conn.Write(ctx, websocket.MessageText, b) != nil {
		return errors.New("Could not send the Encore command")
	}
	return nil
}
func (e *encoreClient) control(ctx context.Context, op string) error {
	cmd := map[string]string{"pause": "pause", "resume": "play", "next": "skip_next", "previous": "skip_prev"}[op]
	if op == "toggle" {
		e.mu.Lock()
		playing := e.playing
		e.mu.Unlock()
		cmd = "play"
		if playing {
			cmd = "pause"
		}
	}
	if cmd == "" {
		return errors.New("Unknown playback command")
	}
	return e.command(ctx, cmd, nil)
}
func (e *encoreClient) snapshot(s settings, art *artwork) (nativeView, error) {
	e.mu.Lock()
	if !e.ready {
		e.mu.Unlock()
		return nativeView{}, errors.New(e.status())
	}
	i, pos, playing := e.item, e.positionNow(time.Now()), e.playing
	e.mu.Unlock()
	v := nativeView{Track: i.ID, Title: i.Name, Artist: i.artist(), Album: i.Album.Name, Duration: i.Duration, Position: pos, Playing: playing, Server: s.activeServer(), ID: s.ID}
	if art != nil {
		r := q2spot.Row{URI: "encore-cover", Context: i.URI}
		v.Cover, _ = art.get(nativeCoverKey(r), i.cover(300), 300)
	}
	return v, nil
}
func (e *encoreClient) browse(ctx context.Context, op string, args []string) q2spot.Reply {
	arg := func(n int) string {
		if n < len(args) {
			return args[n]
		}
		return ""
	}
	success := func(err error) q2spot.Reply {
		if err != nil {
			return failure(err.Error())
		}
		return reply()
	}
	switch op {
	case "caps", "capabilities":
		return reply()
	case "play":
		e.playMu.Lock()
		defer e.playMu.Unlock()
		if e.web != nil && webOn.Load() && len(args) > 2 && spotifyURI(arg(2)) {
			return e.playWeb(ctx, arg(0), arg(1), arg(2))
		}
		if len(args) > 2 && arg(2) != "" && (strings.HasPrefix(arg(0), "spotify:playlist:") || strings.HasPrefix(arg(0), "spotify:album:")) {
			return e.playContext(ctx, args)
		}
		uri := arg(0)
		if len(args) > 2 && arg(2) != "" {
			uri = arg(2)
		}
		if !spotifyURI(uri) {
			return failure("Invalid Spotify item")
		}
		return success(e.command(ctx, "play", map[string]any{"uri": uri}))
	case "enqueue":
		return success(e.command(ctx, "add_to_queue", map[string]any{"uri": arg(0)}))
	case "skip":
		n, err := strconv.Atoi(arg(0))
		if err != nil {
			return failure("Invalid queue position")
		}
		e.mu.Lock()
		valid := n >= 0 && n < len(e.queue) && e.queue[n].URI == arg(1)
		e.mu.Unlock()
		if !valid {
			return failure("Queue changed. Reopen Queue.")
		}
		return success(e.command(ctx, "play", map[string]any{"uri": arg(1)}))
	case "settings":
		e.mu.Lock()
		shuffle, repeat := e.shuffle, e.repeat
		e.mu.Unlock()
		mode := "off"
		if shuffle {
			mode = "on"
		}
		if repeat == "" {
			repeat = "off"
		}
		return reply(q2spot.Row{Kind: "setting", URI: "shuffle", Title: mode}, q2spot.Row{Kind: "setting", URI: "repeat", Title: repeat})
	case "shuffle":
		e.shuffleTurn.Add(1)
		return success(e.command(ctx, "set_shuffle", map[string]any{"enabled": arg(0) == "on"}))
	case "repeat":
		mode := arg(0)
		if mode != "off" && mode != "track" && mode != "context" {
			return failure("Invalid repeat mode")
		}
		if err := e.command(ctx, "set_repeat_track", map[string]any{"enabled": false}); err != nil {
			return failure(err.Error())
		}
		if err := e.command(ctx, "set_repeat_context", map[string]any{"enabled": mode == "context"}); err != nil {
			return failure(err.Error())
		}
		if mode == "track" {
			return success(e.command(ctx, "set_repeat_track", map[string]any{"enabled": true}))
		}
		return reply()
	case "queue":
		e.mu.Lock()
		queue := append([]soloEntity(nil), e.queue...)
		e.mu.Unlock()
		var rows []q2spot.Row
		for n, i := range queue {
			if n == 40 {
				break
			}
			rows = append(rows, nativeTrack(i.track(), "", strconv.Itoa(n)))
		}
		return reply(rows...)
	case "downloaded", "download", "downloadstatus", "playdownload":
		return failure("Offline downloads use Local playback mode")
	case "signout":
		return failure("Manage the Spotify login in Local playback mode")
	}
	if e.web != nil && webOn.Load() {
		return e.web.browse(ctx, op, args)
	}
	if err := catalogReady(ctx, "encore"); err != nil {
		return failure("Spotify browsing is still starting. Try again.")
	}
	r, err := appRequestAt(ctx, catalogSocket, op, args...)
	if err != nil {
		return failure(err.Error())
	}
	return r
}
func validEncoreURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "ws" && u.Scheme != "wss") {
		return errors.New("Enter a ws:// or wss:// Encore address without a token")
	}
	return nil
}

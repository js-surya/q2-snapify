package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

type spotifyItem struct {
	ID, URI, Name string
	Artists       []struct{ Name string }
	Owner         struct {
		DisplayName string `json:"display_name"`
	}
	Images []spotifyImage
	Album  struct {
		Name   string
		Images []spotifyImage
	}
	Duration   int   `json:"duration_ms"`
	IsPlayable *bool `json:"is_playable"`
}

func (i spotifyItem) artist() string {
	names := make([]string, 0, len(i.Artists))
	for _, a := range i.Artists {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

type spotifyPage[T any] struct {
	Items []T
	Next  string
}

type deviceInfo struct {
	ID, Name     string
	IsRestricted bool `json:"is_restricted"`
}

type playingState struct {
	Item      *spotifyItem
	Device    deviceInfo
	Progress  int  `json:"progress_ms"`
	IsPlaying bool `json:"is_playing"`
}

func list(op, title, detail, arg string) q2spot.Row {
	return q2spot.Row{Kind: "list", URI: op, Title: title, Subtitle: detail, Context: arg}
}
func action(op, title, arg string) q2spot.Row {
	return q2spot.Row{Kind: "action", URI: op, Title: title, Context: arg}
}
func info(title, detail string) q2spot.Row {
	return q2spot.Row{Kind: "info", Title: title, Subtitle: detail}
}
func reply(rows ...q2spot.Row) q2spot.Reply { return q2spot.Reply{Status: "ok", Rows: rows} }
func failure(message string) q2spot.Reply   { return q2spot.Reply{Status: "error", Message: message} }

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
func opaqueID(s string) bool {
	if len(s) < 1 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func spotifyURI(s string) bool {
	s, ok := strings.CutPrefix(s, "spotify:")
	if !ok {
		return false
	}
	kind, id, ok := strings.Cut(s, ":")
	return ok && (kind == "track" || kind == "album" || kind == "playlist") && opaqueID(id)
}

func track(i spotifyItem, contextURI string, position int) q2spot.Row {
	if !spotifyURI(i.URI) || i.IsPlayable != nil && !*i.IsPlayable {
		return info(i.Name, "Unavailable")
	}
	arg := i.URI
	if contextURI != "" {
		arg = contextURI + "|" + strconv.Itoa(position)
	}
	r := action("sp-play", i.Name, arg)
	r.Subtitle = i.artist()
	return r
}

func pageRows(r q2spot.Reply, next string, offset, limit int) q2spot.Reply {
	if offset >= limit {
		first := 0
		if len(r.Rows) > 0 && r.Rows[0].Kind == "search" {
			first = 1
		}
		r.Rows = slices.Insert(r.Rows, first, q2spot.Row{Kind: "page", URI: "prev", Title: "Previous page", Context: strconv.Itoa(offset - limit)})
	}
	if next != "" {
		r.Rows = append(r.Rows, q2spot.Row{Kind: "page", URI: "next", Title: "Next page", Context: strconv.Itoa(offset + limit)})
	}
	return r
}

func offset(raw string) int {
	n, _ := strconv.Atoi(raw)
	return min(100000, max(0, n))
}

func (c *spotifyClient) play(ctx context.Context, s settings, raw string) error {
	uri, index, hasOffset := strings.Cut(raw, "|")
	if !spotifyURI(uri) || hasOffset && !digits(index) {
		return responseError(400)
	}
	body := map[string]any{}
	if strings.HasPrefix(uri, "spotify:track:") {
		if hasOffset {
			return responseError(400)
		}
		body["uris"] = []string{uri}
	} else {
		body["context_uri"] = uri
		if hasOffset {
			position, err := strconv.Atoi(index)
			if err != nil || position > 100000 {
				return responseError(400)
			}
			body["offset"] = map[string]int{"position": position}
		}
	}
	_, err := c.call(ctx, s.SpotifyID, http.MethodPut, "/me/player/play", url.Values{"device_id": {s.SpotifyDevice}}, body, nil)
	return err
}

func (c *spotifyClient) now(ctx context.Context, s settings) (playingState, int, error) {
	var state playingState
	status, err := c.call(ctx, s.SpotifyID, http.MethodGet, "/me/player", nil, nil, &state)
	return state, status, err
}

func (c *spotifyClient) control(ctx context.Context, s settings, op string) error {
	method := http.MethodPut
	cmd := op
	switch op {
	case "previous", "next":
		method = http.MethodPost
	case "resume":
		cmd = "play"
	case "pause":
	default:
		return responseError(400)
	}
	_, err := c.call(ctx, s.SpotifyID, method, "/me/player/"+cmd, url.Values{"device_id": {s.SpotifyDevice}}, nil, nil)
	return err
}

func spotifySettings(c *spotifyClient, p *spotifyPairing, s settings) q2spot.Reply {
	rows := []q2spot.Row{
		{Kind: "field", URI: "sp-client", Title: "Spotify client ID", Position: s.SpotifyID},
		{Kind: "field", URI: "sp-callback", Title: "Redirect URL", Position: s.SpotifyRedirect},
	}
	signedIn := c.signedIn(s.SpotifyID)
	if p.active() {
		rows = append(rows, q2spot.Row{Kind: "remote", Title: "Scan to sign in"}, action("sp-cancel", "Cancel sign-in", ""))
		return q2spot.Reply{Status: "ok", Message: "refresh", Rows: rows}
	}
	if signedIn {
		rows = append(rows, action("sp-in", "Authorize library access", ""), action("sp-out", "Sign out", ""))
	} else {
		rows = append(rows, action("sp-in", "Sign in to Spotify", ""))
	}
	return reply(rows...)
}

type browseCovers struct {
	art     *artwork
	waiting bool
}

func (b *browseCovers) row(row q2spot.Row, i spotifyItem) q2spot.Row {
	if b.art.thumbnail(row, i) {
		b.waiting = true
	}
	return row
}
func (b *browseCovers) page(r q2spot.Reply) q2spot.Reply {
	if b.waiting && r.Message == "" {
		r.Message = "refresh"
	}
	return r
}

func spotifyPageReply(ctx context.Context, c *spotifyClient, p *spotifyPairing, s settings, op string, args []string, startAudio func() error) (q2spot.Reply, bool) {
	if op == "sp-settings" {
		return spotifySettings(c, p, s), true
	}
	if op == "sp-in" {
		if err := p.start(ctx, s); err != nil {
			return failure(err.Error()), true
		}
		return reply(), true
	}
	if op == "sp-cancel" {
		p.stop()
		return reply(), true
	}
	if op == "sp-out" {
		p.stop()
		if err := c.signOut(); err != nil {
			return failure(err.Error()), true
		}
		return reply(), true
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	if op == "sp-search" {
		return reply(q2spot.Row{Kind: "search", Title: "Search Spotify"}, info("Songs, albums and playlists", "")), true
	}
	if op != "search" && op != "sp-lists" && op != "sp-playlist" && op != "sp-album" &&
		op != "sp-devices" && op != "sp-lyrics" && op != "sp-play" && op != "sp-now" && op != "sp-control" {
		return q2spot.Reply{}, false
	}
	bad := func(err error) (q2spot.Reply, bool) { return failure(err.Error()), true }
	if !c.signedIn(s.SpotifyID) {
		if op == "sp-play" || op == "sp-control" {
			return failure("Sign in under Spotify settings"), true
		}
		return reply(list("sp-settings", "Sign in to Spotify", "", "")), true
	}
	covers := browseCovers{art: c.art}
	switch op {
	case "search":
		term := strings.TrimSpace(arg(0))
		if term == "" {
			return failure("Enter a search term"), true
		}
		pos := offset(arg(1))
		var found struct{ Tracks, Albums, Playlists spotifyPage[spotifyItem] }
		q := url.Values{"q": {term}, "type": {"track,album,playlist"}, "limit": {"5"}, "offset": {strconv.Itoa(pos)}}
		if _, err := c.call(ctx, s.SpotifyID, http.MethodGet, "/search", q, nil, &found); err != nil {
			return bad(err)
		}
		rows := []q2spot.Row{{Kind: "search", Title: "Search Spotify"}}
		for _, i := range found.Tracks.Items {
			if i.ID != "" {
				rows = append(rows, covers.row(track(i, "", 0), i))
			}
		}
		for _, i := range found.Albums.Items {
			if opaqueID(i.ID) {
				rows = append(rows, covers.row(list("sp-album", i.Name, "Album · "+i.artist(), i.ID), i))
			}
		}
		for _, i := range found.Playlists.Items {
			if opaqueID(i.ID) {
				rows = append(rows, covers.row(list("sp-playlist", i.Name, "Playlist · "+i.Owner.DisplayName, i.ID), i))
			}
		}
		if len(rows) == 1 {
			rows = append(rows, info("No results", ""))
		}
		return covers.page(pageRows(reply(rows...), found.Tracks.Next+found.Albums.Next+found.Playlists.Next, pos, 5)), true
	case "sp-lists":
		pos := offset(arg(0))
		var page spotifyPage[spotifyItem]
		q := url.Values{"limit": {"20"}, "offset": {strconv.Itoa(pos)}}
		if _, err := c.call(ctx, s.SpotifyID, http.MethodGet, "/me/playlists", q, nil, &page); err != nil {
			return bad(err)
		}
		var rows []q2spot.Row
		for _, i := range page.Items {
			if opaqueID(i.ID) {
				rows = append(rows, covers.row(list("sp-playlist", i.Name, i.Owner.DisplayName, i.ID), i))
			}
		}
		if len(rows) == 0 {
			rows = append(rows, info("No playlists", ""))
		}
		return covers.page(pageRows(reply(rows...), page.Next, pos, 20)), true
	case "sp-playlist", "sp-album":
		id := arg(0)
		if !opaqueID(id) {
			return failure("Invalid Spotify item"), true
		}
		pos := offset(arg(1))
		q := url.Values{"limit": {"20"}, "offset": {strconv.Itoa(pos)}}
		var rows []q2spot.Row
		uri, next := "", ""
		if op == "sp-playlist" {
			uri = "spotify:playlist:" + id
			rows = append(rows, action("sp-play", "Play playlist", uri))
			var page spotifyPage[struct{ Item, Track *spotifyItem }]
			if status, err := c.call(ctx, s.SpotifyID, http.MethodGet, "/playlists/"+id+"/items", q, nil, &page); err != nil {
				if status == 403 {
					return reply(append(rows, info("Track list unavailable", "Spotify limits browsing to owned and collaborative playlists."))...), true
				}
				return bad(err)
			}
			next = page.Next
			for n, entry := range page.Items {
				i := entry.Item
				if i == nil {
					i = entry.Track
				}
				if i != nil {
					rows = append(rows, covers.row(track(*i, uri, pos+n), *i))
				}
			}
		} else {
			uri = "spotify:album:" + id
			rows = append(rows, action("sp-play", "Play album", uri))
			var page spotifyPage[spotifyItem]
			if _, err := c.call(ctx, s.SpotifyID, http.MethodGet, "/albums/"+id+"/tracks", q, nil, &page); err != nil {
				return bad(err)
			}
			next = page.Next
			for n, i := range page.Items {
				rows = append(rows, track(i, uri, pos+n))
			}
		}
		return covers.page(pageRows(reply(rows...), next, pos, 20)), true
	case "sp-devices":
		var data struct{ Devices []deviceInfo }
		if _, err := c.call(ctx, s.SpotifyID, http.MethodGet, "/me/player/devices", nil, nil, &data); err != nil {
			return bad(err)
		}
		var rows []q2spot.Row
		for _, device := range data.Devices {
			if opaqueID(device.ID) && !device.IsRestricted {
				r := action("sp-device", device.Name, device.ID)
				if device.ID == s.SpotifyDevice {
					r.Subtitle = "Selected"
				}
				rows = append(rows, r)
			}
		}
		if len(rows) == 0 {
			rows = append(rows, info("No Connect devices", "Start Soloist or Encore and sign in."))
		}
		return reply(rows...), true
	}
	if s.SpotifyDevice == "" {
		if op == "sp-play" || op == "sp-control" {
			return failure("Choose a Spotify Connect device"), true
		}
		return reply(list("sp-devices", "Choose Spotify Connect device", "", "")), true
	}
	switch op {
	case "sp-play":
		if err := c.play(ctx, s, arg(0)); err != nil {
			return bad(err)
		}
		if s.activeServer() != "" {
			if err := startAudio(); err != nil {
				return failure("Spotify started. " + err.Error()), true
			}
			return reply(), true
		}
		return q2spot.Reply{Status: "ok", Message: "Playing on Spotify Connect"}, true
	case "sp-control":
		cmd := arg(0)
		if cmd == "toggle" {
			state, _, err := c.now(ctx, s)
			if err != nil {
				return bad(err)
			}
			cmd = "resume"
			if state.Device.ID == s.SpotifyDevice && state.IsPlaying {
				cmd = "pause"
			}
		}
		if err := c.control(ctx, s, cmd); err != nil {
			return bad(err)
		}
		if cmd == "resume" && s.activeServer() != "" {
			if err := startAudio(); err != nil {
				return failure("Spotify resumed. " + err.Error()), true
			}
		}
		return reply(), true
	case "sp-now", "sp-lyrics":
		state, status, err := c.now(ctx, s)
		if err != nil {
			return bad(err)
		}
		if status == 204 || state.Item == nil || state.Device.ID != s.SpotifyDevice {
			return reply(info("Nothing playing on this device", ""), list("sp-devices", "Spotify Connect device", "", "")), true
		}
		if op == "sp-lyrics" {
			lines, err := c.lyricLines(ctx, *state.Item)
			if err != nil {
				return bad(err)
			}
			if len(lines) == 0 {
				return q2spot.Reply{Status: "ok", Message: "refresh", Rows: []q2spot.Row{info("No synced lyrics found", "")}}, true
			}
			current := sort.Search(len(lines), func(i int) bool { return lines[i].ms > state.Progress }) - 1
			rows := []q2spot.Row{info(state.Item.Name, "")}
			for _, line := range lines[max(0, current):min(len(lines), current+4)] {
				if line.text != "" {
					rows = append(rows, info(line.text, ""))
				}
			}
			return q2spot.Reply{Status: "ok", Message: "refresh", Rows: rows}, true
		}
		cmd, label := "resume", "Resume"
		if state.IsPlaying {
			cmd, label = "pause", "Pause"
		}
		detail := state.Item.artist()
		if state.Item.Album.Name != "" {
			detail = strings.TrimPrefix(detail+" · "+state.Item.Album.Name, " · ")
		}
		title := info(state.Item.Name, detail)
		title.URI = "current-track"
		title.Context = state.Item.URI
		covers.row(title, *state.Item)
		primary := action("sp-control", label, cmd)
		if s.activeServer() != "" && state.IsPlaying && q2AudioState() != "playing" {
			primary = action("listen", "Listen on Q2", "")
		}
		if state.Item.Duration > 0 {
			elapsed, total := min(max(0, state.Progress), state.Item.Duration)/1000, state.Item.Duration/1000
			primary.Subtitle = fmt.Sprintf("%d:%02d / %d:%02d", elapsed/60, elapsed%60, total/60, total%60)
		}
		rows := []q2spot.Row{title, primary, action("sp-control", "Next track", "next")}
		if primary.URI == "listen" {
			rows = append(rows, action("sp-control", label, cmd))
		}
		rows = append(rows, action("sp-control", "Previous track", "previous"), list("sp-lyrics", "Lyrics", "", ""))
		return q2spot.Reply{Status: "ok", Message: "refresh", Rows: rows}, true
	}
	return q2spot.Reply{}, false
}

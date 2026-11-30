package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

func nativeTrack(i spotifyItem, contextURI, position string) q2spot.Row {
	return q2spot.Row{Kind: "track", URI: i.URI, Title: i.Name, Subtitle: i.artist(), Context: contextURI, Position: position}
}

func nativeItem(i spotifyItem, kind string) q2spot.Row {
	return q2spot.Row{Kind: kind, URI: "spotify:" + kind + ":" + i.ID, Title: i.Name, Subtitle: i.artist()}
}

func nativeAPI(ctx context.Context, c *spotifyClient, s settings, op string, args []string) q2spot.Reply {
	arg := func(n int) string {
		if n < len(args) {
			return args[n]
		}
		return ""
	}
	fail := func(err error) q2spot.Reply {
		if err == responseError(403) && (op == "liked" || op == "albums" || op == "artists") {
			return failure("Reconnect Spotify in Snapify Setup to allow library access")
		}
		return failure(err.Error())
	}
	call := func(method, path string, q url.Values, dst any) error {
		_, err := c.call(ctx, s.SpotifyID, method, path, q, nil, dst)
		return err
	}
	if op == "caps" || op == "capabilities" {
		return reply()
	}
	if !c.signedIn(s.SpotifyID) {
		return failure("Sign in through Library → Apps → Snapify Setup")
	}
	if op == "account" {
		return reply(q2spot.Row{Kind: "account", Title: "Snapify", Subtitle: "Soloist / Encore"})
	}
	switch op {
	case "play", "skip":
		uri := arg(0)
		if op == "skip" {
			uri = arg(1)
		} else if arg(1) != "" {
			uri += "|" + arg(1)
		}
		if err := c.play(ctx, s, uri); err != nil {
			return fail(err)
		}
		return reply()
	case "enqueue":
		if !strings.HasPrefix(arg(0), "spotify:track:") || !spotifyURI(arg(0)) {
			return failure("Invalid track")
		}
		if err := call("POST", "/me/player/queue", url.Values{"device_id": {s.SpotifyDevice}, "uri": {arg(0)}}, nil); err != nil {
			return fail(err)
		}
		return reply()
	case "shuffle", "repeat":
		q := url.Values{"device_id": {s.SpotifyDevice}}
		if op == "shuffle" {
			if arg(0) != "on" && arg(0) != "off" {
				return failure("Invalid shuffle mode")
			}
			q.Set("state", strconv.FormatBool(arg(0) == "on"))
		} else {
			if arg(0) != "off" && arg(0) != "context" && arg(0) != "track" {
				return failure("Invalid repeat mode")
			}
			q.Set("state", arg(0))
		}
		if err := call("PUT", "/me/player/"+op, q, nil); err != nil {
			return fail(err)
		}
		return reply()
	case "settings":
		var state struct {
			Shuffle bool   `json:"shuffle_state"`
			Repeat  string `json:"repeat_state"`
		}
		if err := call("GET", "/me/player", nil, &state); err != nil {
			return fail(err)
		}
		shuffle := "off"
		if state.Shuffle {
			shuffle = "on"
		}
		if state.Repeat == "" {
			state.Repeat = "off"
		}
		return reply(q2spot.Row{Kind: "setting", URI: "shuffle", Title: shuffle}, q2spot.Row{Kind: "setting", URI: "repeat", Title: state.Repeat})
	case "signout":
		if err := c.control(ctx, s, "pause"); err != nil {
			return fail(err)
		}
		if err := c.signOut(); err != nil {
			return fail(err)
		}
		return reply()
	case "downloaded", "download", "downloadstatus", "playdownload":
		return failure("Offline downloads are unavailable with Soloist / Encore")
	case "queue":
		var queue struct {
			Current *spotifyItem `json:"currently_playing"`
			Queue   []spotifyItem
		}
		if err := call("GET", "/me/player/queue", nil, &queue); err != nil {
			return fail(err)
		}
		var rows []q2spot.Row
		for n, i := range queue.Queue {
			if n == 40 {
				break
			}
			rows = append(rows, nativeTrack(i, "", strconv.Itoa(n)))
		}
		return reply(rows...)
	}
	const limit = 20
	pos := offset(arg(0))
	q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(pos)}}
	result := reply()
	page := func(next string) {
		if next != "" {
			result.Cursor = strconv.Itoa(pos + limit)
		}
	}
	switch op {
	case "playlists":
		var data spotifyPage[spotifyItem]
		if err := call("GET", "/me/playlists", q, &data); err != nil {
			return fail(err)
		}
		for _, i := range data.Items {
			r := nativeItem(i, "playlist")
			r.Subtitle = i.Owner.DisplayName
			result.Rows = append(result.Rows, r)
		}
		page(data.Next)
	case "liked":
		var data spotifyPage[struct{ Track spotifyItem }]
		if err := call("GET", "/me/tracks", q, &data); err != nil {
			return fail(err)
		}
		for _, i := range data.Items {
			result.Rows = append(result.Rows, nativeTrack(i.Track, "", ""))
		}
		page(data.Next)
	case "albums":
		var data spotifyPage[struct{ Album spotifyItem }]
		if err := call("GET", "/me/albums", q, &data); err != nil {
			return fail(err)
		}
		for _, i := range data.Items {
			result.Rows = append(result.Rows, nativeItem(i.Album, "album"))
		}
		page(data.Next)
	case "artists":
		q.Del("offset")
		q.Set("type", "artist")
		if arg(0) != "" {
			q.Set("after", arg(0))
		}
		var data struct {
			Artists struct {
				Items   []spotifyItem
				Next    string
				Cursors struct{ After string }
			}
		}
		if err := call("GET", "/me/following", q, &data); err != nil {
			return fail(err)
		}
		for _, i := range data.Artists.Items {
			result.Rows = append(result.Rows, nativeItem(i, "artist"))
		}
		if data.Artists.Next != "" {
			result.Cursor = data.Artists.Cursors.After
		}
	case "playlist", "album", "artist":
		prefix := "spotify:" + op + ":"
		id := strings.TrimPrefix(arg(0), prefix)
		if !opaqueID(id) {
			return failure("Invalid Spotify item")
		}
		pos = offset(arg(1))
		q.Set("offset", strconv.Itoa(pos))
		if op == "playlist" {
			var data spotifyPage[struct{ Item, Track *spotifyItem }]
			err := call("GET", "/playlists/"+id+"/items", q, &data)
			if err == responseError(403) {
				return reply(q2spot.Row{Kind: "track", URI: prefix + id, Title: "Play playlist", Subtitle: "Track list restricted by Spotify"})
			}
			if err != nil {
				return fail(err)
			}
			for n, e := range data.Items {
				i := e.Item
				if i == nil {
					i = e.Track
				}
				if i != nil {
					result.Rows = append(result.Rows, nativeTrack(*i, prefix+id, strconv.Itoa(pos+n)))
				}
			}
			page(data.Next)
		} else if op == "album" {
			var data spotifyPage[spotifyItem]
			if err := call("GET", "/albums/"+id+"/tracks", q, &data); err != nil {
				return fail(err)
			}
			for n, i := range data.Items {
				result.Rows = append(result.Rows, nativeTrack(i, prefix+id, strconv.Itoa(pos+n)))
			}
			page(data.Next)
		} else {
			var data spotifyPage[spotifyItem]
			if err := call("GET", "/artists/"+id+"/albums", q, &data); err != nil {
				return fail(err)
			}
			for _, i := range data.Items {
				result.Rows = append(result.Rows, nativeItem(i, "album"))
			}
			page(data.Next)
		}
	case "search":
		category, term := arg(0), strings.TrimSpace(arg(1))
		kind := map[string]string{"tracks": "track", "albums": "album", "artists": "artist", "playlists": "playlist"}[category]
		if kind == "" || term == "" {
			return failure("Enter a search term")
		}
		pos = offset(arg(2))
		q.Set("offset", strconv.Itoa(pos))
		q.Set("q", term)
		q.Set("type", kind)
		q.Set("limit", "10")
		var data struct{ Tracks, Albums, Artists, Playlists spotifyPage[spotifyItem] }
		if err := call("GET", "/search", q, &data); err != nil {
			return fail(err)
		}
		found := map[string]spotifyPage[spotifyItem]{"track": data.Tracks, "album": data.Albums, "artist": data.Artists, "playlist": data.Playlists}[kind]
		for _, i := range found.Items {
			if i.ID == "" {
				continue
			}
			r := nativeItem(i, kind)
			if kind == "track" {
				r = nativeTrack(i, "", "")
			}
			result.Rows = append(result.Rows, r)
		}
		if found.Next != "" {
			result.Cursor = strconv.Itoa(pos + 10)
		}
	default:
		return failure(fmt.Sprintf("Unsupported Spotify operation: %s", op))
	}
	return result
}

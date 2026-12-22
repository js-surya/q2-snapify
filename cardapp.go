package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

// Q2 Pod 2.0.2 dropped its built-in Spotify page: Spotify is the card app q2-librespot
// (.librespot, id librespot, source=1), whose pages the firmware's generic card-app host asks for
// from the level "menu". Snapify's adapter answers the built-in browser's ops, so in card mode
// cardBrowse puts them in the card-app kinds, as q2-librespot's src/q2card.rs does: list (uri
// the op, context its arguments), action, switch, info, search and nowplaying. A row has one
// context, so several arguments are joined by tabs there and split again here; Position carries
// the op a held Play/Pause sends. Downloads, Local Spotify and signing out stay the Spotify
// app's: Snapify's page has none of them.

var cardMenu = [][2]string{
	{"liked", "Liked Songs"},
	{"playlists", "Playlists"},
	{"albums", "Albums"},
	{"artists", "Artists"},
	{"queue", "Queue"},
	{"settings", "Playback"},
}

func cardItem(kind, uri, context, title, subtitle string) q2spot.Row {
	return q2spot.Row{Kind: kind, URI: uri, Context: context, Title: title, Subtitle: subtitle}
}

func cardPage(rows ...q2spot.Row) q2spot.Reply { return q2spot.Reply{Status: "ok", Rows: rows} }

// cardBrowse answers one card-app request through inner, the built-in browser's ops. nowPlaying
// is whether the firmware lists the caps word "nowplaying".
func cardBrowse(op string, raw []string, inner func(string, []string) q2spot.Reply, nowPlaying bool) q2spot.Reply {
	var args []string
	for _, a := range raw {
		args = append(args, strings.Split(a, "\t")...)
	}
	if op == "enqueue" && len(args) > 1 {
		args = args[len(args)-1:] // a held Play/Pause sends the play context: the track is last
	}
	switch op {
	case "menu":
		rows := []q2spot.Row{cardItem("search", "search", "", "Search", ""), cardItem("nowplaying", "nowplaying", "", "Now Playing", "")}
		for _, m := range cardMenu {
			rows = append(rows, cardItem("list", m[0], "", m[1], ""))
		}
		return cardPage(rows...)
	case "search":
		if len(args) == 1 {
			var rows []q2spot.Row
			for _, c := range [][2]string{{"tracks", "Tracks"}, {"albums", "Albums"}, {"artists", "Artists"}, {"playlists", "Playlists"}} {
				rows = append(rows, cardItem("list", "search", c[0]+"\t"+args[0], c[1], ""))
			}
			return cardPage(rows...)
		}
	}
	r := inner(op, args)
	if r.Status != "ok" {
		return r
	}
	rows := make([]q2spot.Row, 0, len(r.Rows))
	for _, row := range r.Rows {
		rows = append(rows, cardRow(op, row))
	}
	switch op {
	case "play", "skip":
		if nowPlaying {
			r.Message = "nowplaying"
		}
	}
	r.Rows = rows
	return r
}

// cardRow is one of the built-in browser's rows from op's reply, in the card-app kinds.
func cardRow(op string, r q2spot.Row) q2spot.Row {
	at := r.Position
	out := r
	out.Position = ""
	switch r.Kind {
	case "album", "artist":
		out.Kind, out.URI, out.Context = "list", r.Kind, r.URI
	case "playlist":
		out.Kind, out.URI, out.Context = "list", "playlist", r.URI
	case "track":
		out.Kind = "action"
		switch {
		case op == "queue":
			out.URI, out.Context = "skip", at+"\t"+r.URI
		case r.Context == "":
			out.URI, out.Context, out.Position = "play", r.URI, "enqueue"
		default:
			out.URI, out.Context, out.Position = "play", r.Context+"\t"+at+"\t"+r.URI, "enqueue"
		}
	case "setting":
		if r.URI == "shuffle" {
			on := r.Title == "on"
			next, shown := "on", "off"
			if on {
				next, shown = "off", "on"
			}
			return q2spot.Row{Kind: "switch", URI: "shuffle", Title: "Shuffle", Subtitle: shown, Context: next}
		}
		shown, next := "Off", "context"
		switch r.Title {
		case "context":
			shown, next = "All", "track"
		case "track":
			shown, next = "One", "off"
		}
		return q2spot.Row{Kind: "action", URI: "repeat", Title: "Repeat", Subtitle: shown, Context: next}
	default:
		return q2spot.Row{Kind: "info", Title: r.Title, Subtitle: r.Subtitle}
	}
	return out
}

// firmwareCaps reports whether the firmware lists word among its card-app features.
func firmwareCaps(word string) bool {
	b, err := os.ReadFile("/tmp/q2-addon.caps")
	if err != nil {
		return false
	}
	for _, w := range strings.Fields(string(b)) {
		if w == word {
			return true
		}
	}
	return false
}

// browseOps are the built-in browser's ops, which the catalog helper and Encore answer; any other
// op on the page is Setup's.
var browseOps = map[string]bool{
	"liked": true, "playlists": true, "albums": true, "artists": true, "queue": true, "settings": true,
	"account": true, "search": true, "album": true, "artist": true, "playlist": true,
	"play": true, "skip": true, "enqueue": true, "shuffle": true, "repeat": true,
}

// routeCard answers one request on Snapify's page: the browser's levels through browse, and
// Settings (Setup's own levels, whose first is its menu) through setup. spotify is whether the
// Spotify card app's librespot is on the card to browse with.
func routeCard(op string, args []string, setup, browse func(string, []string) q2spot.Reply, nowPlaying, spotify bool) q2spot.Reply {
	settings := cardItem("list", "app-settings", "", "Settings", "")
	switch {
	case op == "menu" && !spotify:
		return cardPage(info("Install Spotify from the App Store", "Open it once and sign in, then Snapify browses with it"),
			cardItem("list", "web-setup", "", "Or browse without it", "With your own Spotify developer app"), settings)
	case op == "menu":
		r := cardBrowse(op, args, browse, nowPlaying)
		r.Rows = append(r.Rows, settings)
		return r
	case op == "app-settings":
		return setup("menu", nil)
	case op == "account" && !spotify:
		return setup("web-setup", nil)
	case op == "account":
		r := cardBrowse(op, args, browse, nowPlaying)
		if r.Status == "ok" {
			r.Rows = append(r.Rows, cardItem("list", "web-setup", "", "Use your own Spotify app instead", ""))
		}
		return r
	case browseOps[op]:
		return cardBrowse(op, args, browse, nowPlaying)
	}
	return setup(op, args)
}

// settingsFailure is the page for a Settings request that failed: "starting" while its socket
// can't be reached, else Settings' own answer.
func settingsFailure(err error) q2spot.Reply {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return failure("Snapify Settings are starting; try again shortly")
	}
	return failure(err.Error())
}

func cardRoute(ctx context.Context, op string, args []string) q2spot.Reply {
	setup := func(op string, args []string) q2spot.Reply {
		r, err := appRequest(ctx, op, args...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Snapify Settings: %q: %v\n", op, err) // the op alone: arguments may be secrets
			return settingsFailure(err)
		}
		return r
	}
	browse := func(op string, args []string) q2spot.Reply { return nativeBrowse(ctx, op, args) }
	var r q2spot.Reply
	if webOn.Load() {
		r = routeWeb(op, args, setup, browse, firmwareCaps("nowplaying"))
	} else {
		r = routeCard(op, args, setup, browse, firmwareCaps("nowplaying"), catalogInstalled())
	}
	if op == "menu" && r.Status == "ok" {
		placeMenuIcons(artDir, r.Rows)
	}
	return r
}

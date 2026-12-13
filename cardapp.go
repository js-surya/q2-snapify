package main

import (
	"context"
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
// the op a held Play/Pause sends.

var cardMenu = [][2]string{
	{"liked", "Liked Songs"},
	{"playlists", "Playlists"},
	{"albums", "Albums"},
	{"artists", "Artists"},
	{"queue", "Queue"},
	{"settings", "Playback Settings"},
	{"account", "Account"},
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
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch op {
	case "menu":
		rows := []q2spot.Row{cardItem("search", "", "", "Search", ""), cardItem("nowplaying", "", "", "Now Playing", "")}
		for _, m := range cardMenu {
			rows = append(rows, cardItem("list", m[0], "", m[1], ""))
		}
		return cardPage(rows...)
	case "downloads":
		return cardPage(
			cardItem("list", "collections", "", "Downloaded Playlists", ""),
			cardItem("list", "downloaded", "", "Downloaded Tracks", ""),
			cardItem("list", "jobs", "", "Download Progress", ""),
			cardItem("list", "removeask", "all\t", "Clear All Downloads…", "Keeps login and settings"))
	case "jobmenu":
		var rows []q2spot.Row
		for _, a := range [][2]string{{"pause", "Pause"}, {"resume", "Resume"}, {"cancel", "Cancel Download"}, {"retry", "Retry Failed"}, {"update", "Update Download"}} {
			rows = append(rows, cardItem("action", "job", arg(0)+"\t"+a[0], a[1], ""))
		}
		rows = append(rows, cardItem("list", "removeask", "collections\t"+arg(0), "Remove Download", ""))
		return cardPage(rows...)
	case "removeask":
		r := inner("remove", []string{arg(0), arg(1)})
		if r.Status != "ok" {
			return r
		}
		warn := ""
		if arg(0) == "tracks" {
			warn = "Track removal can make playlists incomplete"
		}
		return cardPage(info(r.Message, warn), cardItem("action", "remove", arg(0)+"\t"+arg(1)+"\tconfirm", "Remove", ""))
	case "signoutask":
		return cardPage(cardItem("action", "signout", "", "Sign Out", "Removes the login and downloads"))
	case "search":
		if len(args) == 1 {
			var rows []q2spot.Row
			for _, c := range [][2]string{{"tracks", "Tracks"}, {"albums", "Albums"}, {"artists", "Artists"}, {"playlists", "Playlists"}} {
				rows = append(rows, cardItem("list", "search", c[0]+"\t"+args[0], c[1], ""))
			}
			return cardPage(rows...)
		}
	}
	firstPage := false
	switch op {
	case "liked":
		firstPage = len(args) == 0
	case "playlist", "collection":
		firstPage = len(args) <= 1
	}
	r := inner(op, args)
	if r.Status != "ok" {
		return r
	}
	rows := make([]q2spot.Row, 0, len(r.Rows)+2)
	if firstPage {
		switch op {
		case "liked":
			rows = append(rows, cardItem("action", "downloadliked", "", "Download Liked Songs", "For offline listening"))
		case "playlist":
			rows = append(rows, cardItem("action", "download", arg(0), "Download Playlist", "For offline listening"))
		case "collection":
			rows = append(rows, cardItem("list", "jobmenu", arg(0), "Download Controls", "Update, retry, pause, resume or cancel"))
		}
	}
	for _, row := range r.Rows {
		rows = append(rows, cardRow(op, row))
	}
	switch op {
	case "play", "skip", "playcollection", "playdownload":
		if nowPlaying {
			r.Message = "nowplaying"
		}
	case "account":
		rows = append(rows, cardItem("list", "signoutask", "", "Sign Out", ""))
	case "jobs":
		r.Message = "refresh"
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
		out.Kind, out.URI, out.Context, out.Position = "list", "playlist", r.URI, "download"
	case "collection":
		out.Kind, out.URI, out.Context = "list", "collection", r.URI
	case "job":
		return q2spot.Row{Kind: "list", URI: "jobmenu", Context: r.URI, Title: r.Context, Subtitle: r.Title + " · " + r.Subtitle}
	case "track":
		out.Kind = "action"
		switch {
		case op == "queue":
			out.URI, out.Context = "skip", at+"\t"+r.URI
		case op == "collection":
			out.URI, out.Context = "playcollection", r.Context+"\t"+at
		case op == "downloaded":
			out.URI, out.Context = "playdownload", r.URI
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
	"account": true, "search": true, "album": true, "artist": true, "playlist": true, "collection": true,
	"collections": true, "downloaded": true, "jobs": true, "jobmenu": true, "job": true, "removeask": true,
	"remove": true, "signoutask": true, "signout": true, "play": true, "skip": true, "enqueue": true,
	"shuffle": true, "repeat": true, "playcollection": true, "playdownload": true, "download": true,
	"downloadliked": true, "downloads": true,
}

// routeCard answers one request on Snapify's page: the browser's levels through browse, and
// Settings (Setup's own levels, whose first is its menu) through setup. spotify is whether the
// Spotify card app's librespot is on the card to browse with.
func routeCard(op string, args []string, setup, browse func(string, []string) q2spot.Reply, nowPlaying, spotify bool) q2spot.Reply {
	settings := cardItem("list", "snapify-settings", "", "Settings", "Encore, Snapcast and playback")
	switch {
	case op == "menu" && !spotify:
		return cardPage(info("Install Spotify from the App Store", "Open it once and sign in, then Snapify browses with it"), settings)
	case op == "menu":
		r := cardBrowse(op, args, browse, nowPlaying)
		r.Rows = append(r.Rows, settings)
		return r
	case op == "snapify-settings":
		return setup("menu", nil)
	case browseOps[op]:
		return cardBrowse(op, args, browse, nowPlaying)
	}
	return setup(op, args)
}

func cardRoute(ctx context.Context, op string, args []string) q2spot.Reply {
	setup := func(op string, args []string) q2spot.Reply {
		r, err := appRequest(ctx, op, args...)
		if err != nil {
			return failure("Snapify Settings are starting; try again shortly")
		}
		return r
	}
	browse := func(op string, args []string) q2spot.Reply { return nativeBrowse(ctx, op, args) }
	return routeCard(op, args, setup, browse, firmwareCaps("nowplaying"), catalogInstalled())
}

package main

import (
	"errors"
	"net"
	"os"
	"reflect"
	"testing"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

type call struct {
	op   string
	args []string
}

func recorder(reply q2spot.Reply) (*[]call, func(string, []string) q2spot.Reply) {
	calls := &[]call{}
	return calls, func(op string, args []string) q2spot.Reply {
		*calls = append(*calls, call{op, append([]string(nil), args...)})
		return reply
	}
}

func TestCardRowKinds(t *testing.T) {
	track := q2spot.Row{Kind: "track", URI: "spotify:track:t", Title: "Song", Context: "spotify:album:a", Position: "3"}
	got := cardRow("album", track)
	want := q2spot.Row{Kind: "action", URI: "play", Title: "Song", Context: "spotify:album:a\t3\tspotify:track:t", Position: "enqueue"}
	if got != want {
		t.Fatalf("album track = %#v, want %#v", got, want)
	}
	if r := cardRow("queue", track); r.URI != "skip" || r.Context != "3\tspotify:track:t" || r.Position != "" {
		t.Fatalf("queue track = %#v", r)
	}
	if r := cardRow("artist", q2spot.Row{Kind: "track", URI: "spotify:track:t"}); r.URI != "play" || r.Context != "spotify:track:t" {
		t.Fatalf("track without context = %#v", r)
	}
	if r := cardRow("playlists", q2spot.Row{Kind: "playlist", URI: "spotify:playlist:p", Position: "0"}); r != (q2spot.Row{Kind: "list", URI: "playlist", Context: "spotify:playlist:p"}) {
		t.Fatalf("playlist = %#v", r)
	}
	if r := cardRow("artists", q2spot.Row{Kind: "artist", URI: "spotify:artist:x", Title: "X"}); r.Kind != "list" || r.URI != "artist" || r.Context != "spotify:artist:x" {
		t.Fatalf("artist = %#v", r)
	}
	if r := cardRow("settings", q2spot.Row{Kind: "setting", URI: "shuffle", Title: "on"}); r != (q2spot.Row{Kind: "switch", URI: "shuffle", Title: "Shuffle", Subtitle: "on", Context: "off"}) {
		t.Fatalf("shuffle = %#v", r)
	}
	if r := cardRow("settings", q2spot.Row{Kind: "setting", URI: "repeat", Title: "context"}); r != (q2spot.Row{Kind: "action", URI: "repeat", Title: "Repeat", Subtitle: "All", Context: "track"}) {
		t.Fatalf("repeat = %#v", r)
	}
	if r := cardRow("account", q2spot.Row{Kind: "account", Title: "Snapify", Subtitle: "Soloist"}); r.Kind != "info" || r.Title != "Snapify" {
		t.Fatalf("account = %#v", r)
	}
}

func TestCardMenuListsTheBrowserAndSnapify(t *testing.T) {
	calls, inner := recorder(q2spot.Reply{Status: "ok"})
	r := routeCard("menu", nil, nil, inner, false, true)
	if r.Status != "ok" || len(*calls) != 0 {
		t.Fatalf("menu = %#v, calls %v", r, *calls)
	}
	var kinds, uris []string
	for _, row := range r.Rows {
		kinds = append(kinds, row.Kind)
		uris = append(uris, row.URI)
	}
	if !reflect.DeepEqual(kinds[:2], []string{"search", "nowplaying"}) {
		t.Fatalf("menu starts %v", kinds)
	}
	for _, want := range []string{"liked", "playlists", "albums", "artists", "queue", "settings", "app-settings"} {
		found := false
		for _, u := range uris {
			found = found || u == want
		}
		if !found {
			t.Fatalf("menu lacks %q: %v", want, uris)
		}
	}
	for _, u := range uris {
		if u == "account" {
			t.Fatal("Account belongs in Settings, not beside it")
		}
		if u == "downloads" || u == "album" {
			t.Fatalf("menu still lists %q: downloads and Local Spotify are the Spotify app's", u)
		}
	}
	last := r.Rows[len(r.Rows)-1]
	if last.URI != "app-settings" || last.Title != "Settings" {
		t.Fatalf("menu ends %#v, want Snapify's settings", last)
	}
}

func TestCardSearchAsksForACategory(t *testing.T) {
	calls, inner := recorder(q2spot.Reply{Status: "ok"})
	r := cardBrowse("search", []string{"AC DC"}, inner, false)
	if len(*calls) != 0 || len(r.Rows) != 4 || r.Rows[0].URI != "search" || r.Rows[0].Context != "tracks\tAC DC" {
		t.Fatalf("search = %#v", r)
	}
	cardBrowse("search", []string{"tracks\tterm", "50"}, inner, false)
	if got := (*calls)[0]; got.op != "search" || !reflect.DeepEqual(got.args, []string{"tracks", "term", "50"}) {
		t.Fatalf("search page = %#v", got)
	}
}

func TestCardSplitsContextAndMapsRows(t *testing.T) {
	calls, inner := recorder(q2spot.Reply{Status: "ok", Cursor: "50", Rows: []q2spot.Row{{Kind: "track", URI: "spotify:track:t", Context: "spotify:album:a", Position: "0"}}})
	r := cardBrowse("album", []string{"spotify:album:a"}, inner, false)
	if got := (*calls)[0]; got.op != "album" || !reflect.DeepEqual(got.args, []string{"spotify:album:a"}) {
		t.Fatalf("inner call = %#v", got)
	}
	if r.Cursor != "50" || r.Rows[0].Kind != "action" || r.Rows[0].URI != "play" {
		t.Fatalf("album page = %#v", r)
	}
	cardBrowse("play", []string{"spotify:album:a\t3\tspotify:track:t"}, inner, false)
	if got := (*calls)[1]; !reflect.DeepEqual(got.args, []string{"spotify:album:a", "3", "spotify:track:t"}) {
		t.Fatalf("play args = %#v", got.args)
	}
}

func TestCardEnqueueTakesTheTrack(t *testing.T) {
	calls, inner := recorder(q2spot.Reply{Status: "ok"})
	cardBrowse("enqueue", []string{"spotify:album:a\t3\tspotify:track:t"}, inner, false)
	if got := (*calls)[0]; got.op != "enqueue" || !reflect.DeepEqual(got.args, []string{"spotify:track:t"}) {
		t.Fatalf("enqueue = %#v", got)
	}
}

func TestCardPlayOpensNowPlaying(t *testing.T) {
	_, inner := recorder(q2spot.Reply{Status: "ok"})
	if r := cardBrowse("play", []string{"spotify:track:t"}, inner, true); r.Message != "nowplaying" {
		t.Fatalf("play with the nowplaying word = %#v", r)
	}
	if r := cardBrowse("play", []string{"spotify:track:t"}, inner, false); r.Message != "" {
		t.Fatalf("play without the word = %#v", r)
	}
	failed := func(string, []string) q2spot.Reply { return failure("nope") }
	if r := cardBrowse("play", []string{"spotify:track:t"}, failed, true); r.Status != "error" || r.Message != "nope" {
		t.Fatalf("a failed play = %#v", r)
	}
}

// Downloads, Local Spotify and signing out are the Spotify app's: Snapify's page offers none.
func TestCardHasNoDownloadsOrSignOut(t *testing.T) {
	_, inner := recorder(q2spot.Reply{Status: "ok", Rows: []q2spot.Row{{Kind: "track", URI: "spotify:track:t", Context: "spotify:playlist:p", Position: "0"}}})
	for _, page := range []struct {
		op   string
		args []string
	}{{"liked", nil}, {"playlist", []string{"spotify:playlist:p"}}, {"account", nil}} {
		for _, row := range cardBrowse(page.op, page.args, inner, false).Rows {
			if row.URI == "download" || row.URI == "downloadliked" || row.URI == "jobmenu" || row.URI == "signoutask" {
				t.Fatalf("%s lists %#v", page.op, row)
			}
		}
	}
	if r := cardRow("playlists", q2spot.Row{Kind: "playlist", URI: "spotify:playlist:p"}); r.Position != "" {
		t.Fatalf("holding Play on a playlist still downloads it: %#v", r)
	}
	for _, op := range []string{"download", "downloadliked", "downloads", "jobmenu", "removeask", "remove", "signout", "signoutask", "collection", "downloaded", "playdownload"} {
		if browseOps[op] {
			t.Fatalf("%s still reaches the browser", op)
		}
	}
}

func TestCardRouteSendsSettingsToSetup(t *testing.T) {
	var asked []string
	setup := func(op string, args []string) q2spot.Reply {
		asked = append(asked, op)
		return q2spot.Reply{Status: "ok"}
	}
	browse := func(op string, args []string) q2spot.Reply {
		asked = append(asked, "browse:"+op)
		return q2spot.Reply{Status: "ok"}
	}
	for _, op := range []string{"app-settings", "encore-url", "liked", "audio", "play", "maintenance", "artist"} {
		routeCard(op, []string{"x"}, setup, browse, false, true)
	}
	want := []string{"menu", "encore-url", "browse:liked", "audio", "browse:play", "maintenance", "browse:artist"}
	if !reflect.DeepEqual(asked, want) {
		t.Fatalf("routed %v, want %v", asked, want)
	}
}

func TestCardMenuWithoutSpotify(t *testing.T) {
	r := routeCard("menu", nil, nil, nil, false, false)
	if r.Status != "ok" || len(r.Rows) != 3 || r.Rows[0].Kind != "info" || r.Rows[1].URI != "web-setup" || r.Rows[2].URI != "app-settings" {
		t.Fatalf("menu without the Spotify app = %#v", r)
	}
}

func TestSettingsFailureSaysWhy(t *testing.T) {
	if r := settingsFailure(&net.OpError{Op: "dial", Net: "unix", Err: os.ErrNotExist}); r.Message != "Snapify Settings are starting; try again shortly" {
		t.Fatalf("not listening yet: %q", r.Message)
	}
	if r := settingsFailure(errors.New("Vault is locked")); r.Status != "error" || r.Message != "Vault is locked" {
		t.Fatalf("Settings' own answer is hidden: %#v", r)
	}
}

// Q2 Pod keeps a level's op in 16 bytes (addon.c's lv op[16]): a longer uri arrives cut short.
func TestCardOpsFitTheFirmware(t *testing.T) {
	_, inner := recorder(q2spot.Reply{Status: "ok"})
	setup := func(string, []string) q2spot.Reply { return q2spot.Reply{Status: "ok"} }
	browse := func(op string, a []string) q2spot.Reply { return cardBrowse(op, a, inner, true) }
	for _, spotify := range []bool{true, false} {
		for _, row := range routeCard("menu", nil, setup, browse, true, spotify).Rows {
			if len(row.URI) > 15 {
				t.Fatalf("%q's op %q is cut to %q", row.Title, row.URI, row.URI[:15])
			}
		}
	}
	for op := range browseOps {
		if len(op) > 15 {
			t.Fatalf("browse op %q is too long", op)
		}
	}
}

// Settings' Spotify account row asks "account": with no Spotify card app that is the own-app page,
// and the card app's account page offers the own app too.
func TestSpotifyAccountWorksEitherWay(t *testing.T) {
	var asked []string
	setup := func(op string, _ []string) q2spot.Reply { asked = append(asked, op); return q2spot.Reply{Status: "ok"} }
	browse := func(op string, _ []string) q2spot.Reply {
		asked = append(asked, "browse:"+op)
		return q2spot.Reply{Status: "ok", Rows: []q2spot.Row{{Kind: "account", Title: "Signed in"}}}
	}
	routeCard("account", nil, setup, browse, false, false)
	r := routeCard("account", nil, setup, browse, false, true)
	if !reflect.DeepEqual(asked, []string{"web-setup", "browse:account"}) {
		t.Fatalf("asked %v", asked)
	}
	if last := r.Rows[len(r.Rows)-1]; last.URI != "web-setup" || last.Title != "Use your own Spotify app instead" {
		t.Fatalf("the card app's account page ends %#v", last)
	}
}

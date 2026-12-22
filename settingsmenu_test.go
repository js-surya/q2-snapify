package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

func titles(rows []q2spot.Row) string {
	var t []string
	for _, r := range rows {
		t = append(t, r.Kind+":"+r.URI+":"+r.Title)
	}
	return strings.Join(t, ", ")
}

func TestSettingsIsFourPlainRows(t *testing.T) {
	s := settings{EncoreURL: "wss://encore.example"}
	rows := settingsMenu(s, "Connected", true)
	if got, want := titles(rows), "list:account:Account, list:audio-options:Sound, list:connection:Server, info::Version"; got != want {
		t.Fatalf("Settings:\n got %s\nwant %s", got, want)
	}
	if rows[0].Subtitle != "Spotify card app" || rows[1].Subtitle != "Bit-perfect · 350 ms" || rows[2].Subtitle != "Connected" {
		t.Fatalf("subtitles: %#v", rows)
	}
	if rows := settingsMenu(s, "Connected", false); rows[0].Subtitle != "Not signed in" {
		t.Fatalf("no way to browse: %q", rows[0].Subtitle)
	}
}

func TestSoundSummaryNamesWhatChangesTheSound(t *testing.T) {
	for _, tc := range []struct {
		p    playbackOptions
		want string
	}{
		{playbackOptions{}, "Bit-perfect · 350 ms"},
		{playbackOptions{BufferMS: 800, OutputBits: 16}, "16-bit · 800 ms"},
		{playbackOptions{TrimDB: -3, SpotifyVolume: true}, "Spotify volume · -3 dB · 350 ms"},
	} {
		if got := soundSummary(settings{Audio: tc.p}); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.p, got, tc.want)
		}
	}
}

func TestSettingsSendsANewQ2ToServerFirst(t *testing.T) {
	rows := settingsMenu(settings{}, "", false)
	if rows[0].URI != "connection" || rows[0].Subtitle != "Set up Encore first" {
		t.Fatalf("first run: %s", titles(rows))
	}
}

func TestServerHoldsTheOneTimeSetup(t *testing.T) {
	got := titles(connectionRows(settings{EncoreURL: "wss://encore.example"}, "Connected", false, "Stored in Vault"))
	for _, want := range []string{"action:setup-phone:Link from your phone", "info::Encore", "field:encore-url:Encore address",
		"field:encore-token:Control token", "field:server:Snapcast server", "action:diagnose:Test connection"} {
		if !strings.Contains(got, want) {
			t.Fatalf("Server lacks %q: %s", want, got)
		}
	}
	if got := titles(connectionRows(settings{}, "", true, "")); !strings.HasPrefix(got, "remote::Scan to link Encore, action:phone-cancel:") {
		t.Fatalf("while linking: %s", got)
	}
}

// Sound is a row per setting with its value; each opens its choices, the current one marked.
func TestSoundIsARowPerSetting(t *testing.T) {
	p := playbackOptions{BufferMS: 800}.normalized()
	got := titles(soundRows(p, ""))
	want := "info::Receiving, list:sound-volume:Volume, list:sound-buffer:Buffer, list:sound-depth:Bit depth, list:sound-trim:Headroom, field:sync-offset:Sync delay"
	if got != want {
		t.Fatalf("Sound:\n got %s\nwant %s", got, want)
	}
	rows := soundChoices("sound-buffer", p)
	if len(rows) != 3 || rows[2].URI != "buffer" || rows[2].Context != "800" || rows[2].Subtitle != "Current" || rows[1].Subtitle != "" {
		t.Fatalf("buffer choices: %#v", rows)
	}
	for _, page := range []string{"sound-volume", "sound-depth", "sound-trim"} {
		current := 0
		for _, r := range soundChoices(page, p) {
			if r.Subtitle == "Current" {
				current++
			}
		}
		if current != 1 {
			t.Errorf("%s marks %d choices", page, current)
		}
	}
}

// A page's name must fit beside the clock, or the Q2 cuts it ("Shuffle & R…").
func TestPageNamesFitTheTitleBar(t *testing.T) {
	opens := map[string]string{}
	for _, item := range cardMenu {
		opens[item[0]] = item[1]
	}
	p := playbackOptions{}.normalized()
	for _, r := range append(append(settingsMenu(settings{EncoreURL: "x"}, "", true), soundRows(p, "")...), q2spot.Row{Kind: "list", URI: "app-settings", Title: "Settings"}) {
		if r.Kind == "list" || r.Kind == "field" {
			opens[r.URI] = r.Title
		}
	}
	for op, title := range opens {
		if utf8.RuneCountInString(title) > 11 {
			t.Errorf("%s opens %q: too long for the title bar", op, title)
		}
	}
}

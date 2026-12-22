package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

// settingsMenu is Snapify's Settings: one row for each thing a person comes to change.
// cardApp is whether the Spotify card app is there to browse with. A Q2 without Encore
// starts at Server, where the phone links it.
func settingsMenu(s settings, encoreStatus string, cardApp bool) []q2spot.Row {
	browsing := "Not signed in"
	switch {
	case s.webSignedIn():
		browsing = "Your own Spotify app"
	case cardApp:
		browsing = "Spotify card app"
	}
	account := list("account", "Account", browsing, "")
	sound := list("audio-options", "Sound", soundSummary(s), "")
	server := list("connection", "Server", encoreStatus, "")
	if s.EncoreURL == "" {
		server.Subtitle = "Set up Encore first"
		return []q2spot.Row{server, account, sound, versionRow()}
	}
	return []q2spot.Row{account, sound, server, versionRow()}
}

// soundSummary names whatever changes the sound, else says it's untouched, then the buffer.
func soundSummary(s settings) string {
	p := s.Audio.normalized()
	var parts []string
	if p.SpotifyVolume {
		parts = append(parts, "Spotify volume")
	}
	if p.OutputBits == 16 {
		parts = append(parts, "16-bit")
	}
	if p.TrimDB != 0 {
		parts = append(parts, fmt.Sprintf("%d dB", p.TrimDB))
	}
	if len(parts) == 0 {
		parts = append(parts, "Bit-perfect")
	}
	return strings.Join(append(parts, fmt.Sprintf("%d ms", p.BufferMS)), " · ")
}

// soundRows is Sound: what's arriving, then a row per setting showing its value.
func soundRows(p playbackOptions, receiving string) []q2spot.Row {
	if receiving == "" {
		receiving = "Nothing playing yet"
	}
	volume, depth := "Held at 100% · bit-perfect", "Source bit depth"
	if p.SpotifyVolume {
		volume = "Follows Spotify"
	}
	if p.OutputBits == 16 {
		depth = "16-bit output"
	}
	return []q2spot.Row{
		info("Receiving", receiving),
		list("sound-volume", "Volume", volume, ""),
		list("sound-buffer", "Buffer", fmt.Sprintf("%d ms", p.BufferMS), ""),
		list("sound-depth", "Bit depth", depth, ""),
		list("sound-trim", "Headroom", fmt.Sprintf("%d dB", p.TrimDB), ""),
		{Kind: "field", URI: "sync-offset", Title: "Sync delay", Subtitle: fmt.Sprintf("%d ms, added on top", p.SyncOffsetMS), Position: strconv.Itoa(p.SyncOffsetMS)},
	}
}

// soundChoices is one Sound setting's choices, the ops and arguments Settings already takes,
// with the current one marked.
func soundChoices(page string, p playbackOptions) []q2spot.Row {
	choice := func(op, title, arg string, current bool) q2spot.Row {
		r := action(op, title, arg)
		if current {
			r.Subtitle = "Current"
		}
		return r
	}
	switch page {
	case "sound-volume":
		return []q2spot.Row{choice("spotify-volume", "Hold at 100% (bit-perfect)", "hold", !p.SpotifyVolume),
			choice("spotify-volume", "Follow Spotify volume", "follow", p.SpotifyVolume)}
	case "sound-buffer":
		return []q2spot.Row{choice("buffer", "Low latency · 150 ms", "150", p.BufferMS == 150),
			choice("buffer", "Balanced · 350 ms", "350", p.BufferMS == 350),
			choice("buffer", "High stability · 800 ms", "800", p.BufferMS == 800)}
	case "sound-depth":
		return []q2spot.Row{choice("depth", "Preserve source bit depth", "0", p.OutputBits != 16),
			choice("depth", "Use 16-bit output", "16", p.OutputBits == 16)}
	case "sound-trim":
		return []q2spot.Row{choice("trim", "No digital trim", "0", p.TrimDB == 0),
			choice("trim", "Headroom · -3 dB", "-3", p.TrimDB == -3),
			choice("trim", "Headroom · -6 dB", "-6", p.TrimDB == -6)}
	}
	return nil
}

// connectionRows is Server: what is set once, linking from the phone first.
func connectionRows(s settings, encoreStatus string, linking bool, tokenWhere string) []q2spot.Row {
	if linking {
		return []q2spot.Row{{Kind: "remote", Title: "Scan to link Encore"}, action("phone-cancel", "Cancel", "")}
	}
	if encoreStatus == "" {
		encoreStatus = "Not set up"
	}
	snapcast := s.Server
	if snapcast == "" {
		snapcast = "Blank: audio through Encore"
	}
	test := action("diagnose", "Test connection", "")
	test.Subtitle = "Saves diagnostics to the card"
	rows := []q2spot.Row{
		action("setup-phone", "Link from your phone", ""),
		info("Encore", encoreStatus),
		{Kind: "field", URI: "encore-url", Title: "Encore address", Subtitle: s.EncoreURL, Position: s.EncoreURL},
		{Kind: "field", URI: "encore-token", Title: "Control token", Subtitle: tokenWhere},
		{Kind: "field", URI: "server", Title: "Snapcast server", Subtitle: snapcast, Position: s.Server},
	}
	if active := s.activeServer(); active != "" {
		rows = append(rows, info("Active stream", active))
	}
	return append(rows, test)
}

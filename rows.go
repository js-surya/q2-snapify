package main

import (
	"strings"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

// spotifyItem is a track, album or playlist as Soloist (through Encore) and the artwork code see it.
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

func nativeTrack(i spotifyItem, contextURI, position string) q2spot.Row {
	return q2spot.Row{Kind: "track", URI: i.URI, Title: i.Name, Subtitle: i.artist(), Context: contextURI, Position: position}
}

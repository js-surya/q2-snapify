package main

import (
	"embed"
	"os"
	"path/filepath"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

// The menu's icons, 64 px JPEGs drawn from card/menu-icons/*.svg. Q2 Pod draws a row's cover from
// /tmp/q2-snapify.art/<key>.jpg (the "art" caps word), so the menu shows them as Tidal's lists
// show covers. Only the menu has them: other pages stay plain rows, with no downloads or decoding.
//
//go:embed menuicons/*.jpg
var menuIcons embed.FS

// placeMenuIcons leaves each menu row's icon in dir under the row's cover key, unless it is there.
func placeMenuIcons(dir string, rows []q2spot.Row) {
	for _, row := range rows {
		name := row.URI // the firmware ignores a nowplaying or search row's uri: Now Playing's names its icon
		if row.Kind == "search" {
			name = "search"
		}
		b, err := menuIcons.ReadFile("menuicons/" + name + ".jpg")
		if err != nil {
			continue
		}
		path := filepath.Join(dir, nativeCoverKey(row)+".jpg")
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if os.MkdirAll(dir, 0755) == nil {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, b, 0644) == nil {
				os.Rename(tmp, path)
			}
		}
	}
}

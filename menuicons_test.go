package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

func TestMenuIconsCoverEveryMenuRow(t *testing.T) {
	_, inner := recorder(q2spot.Reply{Status: "ok"})
	setup := func(string, []string) q2spot.Reply { return q2spot.Reply{Status: "ok"} }
	menu := routeCard("menu", nil, setup, func(op string, a []string) q2spot.Reply { return cardBrowse(op, a, inner, true) }, true, true)
	dir := t.TempDir()
	placeMenuIcons(dir, menu.Rows)
	keys := map[string]string{}
	for _, row := range menu.Rows {
		key := nativeCoverKey(row)
		if other, ok := keys[key]; ok {
			t.Fatalf("%q and %q share a cover key: one would show the other's icon", row.Title, other)
		}
		keys[key] = row.Title
		path := filepath.Join(dir, nativeCoverKey(row)+".jpg")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%q (%s) has no icon: %v", row.Title, row.Kind, err)
		}
		if len(b) < 3 || b[0] != 0xff || b[1] != 0xd8 {
			t.Fatalf("%q's icon isn't a JPEG", row.Title)
		}
	}
	// Another page's rows without a uri (info rows) must find no icon under their key.
	if _, err := os.Stat(filepath.Join(dir, nativeCoverKey(q2spot.Row{Kind: "info"})+".jpg")); err == nil {
		t.Fatal("a row without a uri would show a menu icon")
	}
	// Placing them again leaves a file in place, and puts back one that was removed.
	gone := filepath.Join(dir, nativeCoverKey(menu.Rows[len(menu.Rows)-1])+".jpg")
	os.Remove(gone)
	placeMenuIcons(dir, menu.Rows)
	if _, err := os.Stat(gone); err != nil {
		t.Fatal("a removed icon isn't put back")
	}
}

func TestMenuIconKeyIsTheFirmwares(t *testing.T) {
	// FNV-1a 32 over uri, a tab and context, as Q2 Pod's art_file: "liked\t" -> its key.
	row := q2spot.Row{Kind: "list", URI: "liked"}
	if got := nativeCoverKey(row); got != fnvHex("liked\t") {
		t.Fatal(got)
	}
}

func fnvHex(s string) string {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	const hex = "0123456789abcdef"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = hex[h&15]
		h >>= 4
	}
	return string(b)
}

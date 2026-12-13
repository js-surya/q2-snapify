package main

import (
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestCardPackageIsASourceApp(t *testing.T) {
	b, err := os.ReadFile("card/q2app")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		k, v, _ := strings.Cut(line, "=")
		keys[k] = v
	}
	for k, v := range map[string]string{"name": "Snapify", "source": "1", "seek": "1", "needs": "vault", "wifi": "1"} {
		if keys[k] != v {
			t.Errorf("q2app %s=%q, want %q", k, keys[k], v)
		}
	}
	if _, ok := keys["row"]; ok {
		t.Error("q2app names a row: Snapify belongs on Streaming, the default")
	}
	for name, size := range map[string]int{"card/icon.png": 52, "card/icon-40.png": 40} {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		c, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || c.Width != size || c.Height != size {
			t.Errorf("%s is %dx%d (%v), want %d px", name, c.Width, c.Height, err, size)
		}
	}
}

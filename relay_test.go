package main

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// The site's host may add scripts of its own to the return page (Cloudflare does): its policy names
// the page's script by hash, so no other runs where the sign-in code is.
func TestReturnPageRunsOnlyItsOwnScript(t *testing.T) {
	b, err := os.ReadFile("relay/callback.html")
	if err != nil {
		t.Fatal(err)
	}
	_, script, _ := strings.Cut(string(b), "<script>")
	script, _, _ = strings.Cut(script, "</script>")
	sum := sha256.Sum256([]byte(script))
	want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "';"
	if !strings.Contains(string(b), want) {
		t.Fatalf("the policy needs %s", want)
	}
}

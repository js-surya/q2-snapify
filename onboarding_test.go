package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestPhoneSetupRejectsCrossOriginAndConsumesLinkOnce(t *testing.T) {
	const host = "192.168.10.2:8888"
	saved := 0
	h := setupHandler(host, "one-use-secret", func(endpoint, token, server string) error {
		if endpoint != "wss://encore.example/" || token != "private-test-token" || server != "encore.example:1704" {
			t.Fatal("wrong setup values")
		}
		saved++
		return nil
	}, nil)
	form := url.Values{"encore": {"wss://encore.example/"}, "token": {"private-test-token"}, "snapcast": {"encore.example"}}
	request := func(method, path, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "private-test-token") {
			t.Fatal("secret was echoed in the response")
		}
		return w
	}
	if request(http.MethodPost, "/setup/wrong", "").Code != 404 {
		t.Fatal("unguessable setup path was not enforced")
	}
	if request(http.MethodPost, "/setup/one-use-secret", "https://unrelated.example").Code != 403 || saved != 0 {
		t.Fatal("cross-origin submission reached the save callback")
	}
	if w := request(http.MethodGet, "/setup/one-use-secret", ""); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("setup form should be served without caching")
	}
	if request(http.MethodPost, "/setup/one-use-secret", "http://"+host).Code != 200 || saved != 1 {
		t.Fatal("valid setup was not saved exactly once")
	}
	if request(http.MethodPost, "/setup/one-use-secret", "").Code != 410 || saved != 1 {
		t.Fatal("one-use setup link was replayed")
	}
}

func TestFailedVaultSaveDoesNotConsumePhoneSetup(t *testing.T) {
	calls := 0
	h := setupHandler("127.0.0.1", "test", func(_, _, _ string) error {
		calls++
		if calls == 1 {
			return errors.New("vault unavailable")
		}
		return nil
	}, nil)
	for _, status := range []int{503, 200} {
		form := "encore=wss%3A%2F%2Fencore.example%2F&token=test-value&snapcast=encore.example"
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/setup/test", strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("got %d, wanted %d", w.Code, status)
		}
	}
}

func postSetup(h http.Handler, host, path, form string) int {
	r := httptest.NewRequest(http.MethodPost, "http://"+host+path, strings.NewReader(form))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestServerScriptLinksWithoutSnapcastAddress(t *testing.T) {
	var got []string
	h := setupHandler("10.0.0.5:8888", "548001", func(endpoint, token, server string) error {
		got = []string{endpoint, token, server}
		return nil
	}, nil)
	if code := postSetup(h, "10.0.0.5:8888", "/setup/548001", "encore=wss%3A%2F%2Fencore.example&token=t0k"); code != 200 {
		t.Fatal("a blank Snapcast address means audio through Encore:", code)
	}
	if got[0] != "wss://encore.example" || got[1] != "t0k" || got[2] != "" {
		t.Fatal(got)
	}
}

func TestWrongPINsEndSetup(t *testing.T) {
	ended := 0
	h := setupHandler("10.0.0.5:8888", "548001", func(_, _, _ string) error { return nil }, func() { ended++ })
	for i := 0; i < 5; i++ {
		if postSetup(h, "10.0.0.5:8888", "/setup/00000"+strconv.Itoa(i), "") != 404 {
			t.Fatal("wrong PIN")
		}
	}
	if ended != 1 {
		t.Fatal("five wrong PINs should end setup", ended)
	}
	if postSetup(h, "10.0.0.5:8888", "/setup/548001", "encore=wss%3A%2F%2Fencore.example&token=t") == 200 {
		t.Fatal("the right PIN must not work after the lockout")
	}
}

func TestSetupPIN(t *testing.T) {
	for i := 0; i < 50; i++ {
		pin := setupPIN()
		if len(pin) != 6 || strings.Trim(pin, "0123456789") != "" {
			t.Fatal(pin)
		}
	}
}

// A page under no-referrer posts its form with "Origin: null", which setup refuses.
func TestSetupPageLetsBrowsersSendTheirOrigin(t *testing.T) {
	const host = "192.168.10.2:8888"
	w := httptest.NewRecorder()
	setupHandler(host, "pin", nil, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+host+"/setup/pin", nil))
	if got := w.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("Referrer-Policy = %q", got)
	}
}

// The server script prints the reply body when linking fails, so a client that
// doesn't ask for HTML gets the bare message, and a browser still gets the page.
func TestServerScriptGetsPlainTextErrors(t *testing.T) {
	h := setupHandler("10.0.0.5:8888", "548001", func(string, string, string) error { return nil }, nil)
	for _, accept := range []string{"*/*", "text/html,application/xhtml+xml,*/*;q=0.8"} {
		r := httptest.NewRequest(http.MethodPost, "http://10.0.0.5:8888/setup/548001", strings.NewReader("encore=nope&token=t0k"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body, html := w.Body.String(), strings.Contains(accept, "text/html")
		if w.Code != http.StatusBadRequest || strings.Contains(body, "<") == !html ||
			!strings.Contains(body, "Enter a valid Encore WebSocket address and control token.") {
			t.Fatalf("Accept %q: %d %q", accept, w.Code, body)
		}
	}
}

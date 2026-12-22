package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/qr"
)

// pairingPort is the phone setup page's port.
const pairingPort = "8888"

type phoneSetup struct {
	mu     sync.Mutex
	server *http.Server
	stop   context.CancelFunc
	done   chan struct{}
	page   string // "setup" or "spotify", while server is set
}

func (p *phoneSetup) close() {
	p.mu.Lock()
	stop := p.stop
	done := p.done
	p.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
}

func (p *phoneSetup) active(page string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.server != nil && p.page == page
}

func setupIP() (string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, nic := range interfaces {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 || strings.HasPrefix(nic.Name, "tun") || strings.HasPrefix(nic.Name, "tailscale") {
			continue
		}
		addresses, _ := nic.Addrs()
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err == nil && ip.To4() != nil && ip.IsGlobalUnicast() && !ip.IsLoopback() {
				return ip.String(), nil
			}
		}
	}
	return "", errors.New("Connect the Q2 to Wi-Fi first")
}

// encoreReply answers the Encore form: a page for a browser, the bare message for
// the server script, which prints it when linking fails.
func encoreReply(w http.ResponseWriter, r *http.Request, code int, message string) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		writePage(w, code, encorePage, "", message)
		return
	}
	http.Error(w, message, code)
}

func setupHandler(host, secret string, save func(string, string, string) error, completed func()) http.Handler {
	var mu sync.Mutex
	used, wrong := false, 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "same-origin") // no-referrer would make the form's Origin "null"
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mu.Lock()
		defer mu.Unlock()
		if r.Host != host || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(r.URL.Path, "/setup/")), []byte(secret)) != 1 || !strings.HasPrefix(r.URL.Path, "/setup/") || wrong >= maxWrongPINs {
			// The PIN is short enough to type, so a few wrong guesses end setup.
			if r.Host == host && strings.HasPrefix(r.URL.Path, "/setup/") && wrong < maxWrongPINs {
				if wrong++; wrong == maxWrongPINs && completed != nil {
					completed()
				}
			}
			http.NotFound(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+host {
			http.Error(w, "Open the setup link shown on the Q2.", http.StatusForbidden)
			return
		}
		if used {
			http.Error(w, "This setup link has already been used.", http.StatusGone)
			return
		}
		if r.Method == http.MethodGet {
			writePage(w, http.StatusOK, encorePage, "", "")
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil {
			http.Error(w, "Invalid setup form", http.StatusBadRequest)
			return
		}
		endpoint, token, server := strings.TrimSpace(r.PostForm.Get("encore")), strings.TrimSpace(r.PostForm.Get("token")), strings.TrimSpace(r.PostForm.Get("snapcast"))
		if validEncoreURL(endpoint) != nil || token == "" || len(token) > 2048 || strings.ContainsAny(token, "\r\n\x00") {
			encoreReply(w, r, http.StatusBadRequest, "Enter a valid Encore WebSocket address and control token.")
			return
		}
		server, err := serverAddress(server)
		if err != nil {
			encoreReply(w, r, http.StatusBadRequest, "Enter a valid Snapcast host and audio port.")
			return
		}
		if err := save(endpoint, token, server); err != nil {
			encoreReply(w, r, http.StatusServiceUnavailable, "Could not save setup. Check the Q2 and try again.")
			return
		}
		used = true
		encoreReply(w, r, http.StatusOK, "saved")
		if completed != nil {
			completed()
		}
	})
}

const maxWrongPINs = 5

// setupPIN is six random digits: easy to type into the server script, and
// five wrong guesses end setup.
func setupPIN() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	return fmt.Sprintf("%06d", n.Int64())
}

// start serves the Encore form, which the server script also posts to.
func (p *phoneSetup) start(ctx context.Context, save func(string, string, string) error) error {
	return p.serve(ctx, "setup", 5*time.Minute, "Scan with a phone, or enter the address and PIN in the server setup script. Expires in 5 minutes.",
		func(host, pin string, done func()) http.Handler { return setupHandler(host, pin, save, done) })
}

// startWeb serves the Spotify sign-in, with time to make an app on Spotify's site.
func (p *phoneSetup) startWeb(ctx context.Context, client string, w *webBrowser) error {
	return p.serve(ctx, "spotify", 20*time.Minute, "Scan with a phone on the same Wi-Fi. Expires in 20 minutes.",
		func(host, pin string, done func()) http.Handler { return newWebSession(host, pin, client, w, done) })
}

// pairLines is what the Q2's QR screen shows, as its status file has it.
func pairLines(host, page, pin, note string) (string, error) {
	link := (&url.URL{Scheme: "http", Host: host, Path: "/" + page + "/" + pin}).String()
	code, err := qr.Encode([]byte(link))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("addr=%s\nqrsize=%d\nqr=%s\npin=%s\nnote=%s\n", host, code.Size, code.Hex(), pin, note), nil
}

func (p *phoneSetup) serve(ctx context.Context, page string, lasts time.Duration, note string, handler func(host, pin string, done func()) http.Handler) error {
	if !p.active(page) {
		p.close() // the other page's session: one fits on the port
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil {
		return nil
	}
	ip, err := setupIP()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(ip, pairingPort))
	if err != nil {
		return errors.New("Setup port is busy; cancel other sign-in sessions first")
	}
	secret := setupPIN()
	host := listener.Addr().String()
	lines, err := pairLines(host, page, secret, note)
	if err == nil {
		err = status.setPair(lines)
	}
	if err != nil {
		listener.Close()
		return err
	}
	setupCtx, cancel := context.WithTimeout(ctx, lasts)
	p.stop = cancel
	p.done = make(chan struct{})
	done := p.done
	server := &http.Server{ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 25 * time.Second, MaxHeaderBytes: 8192}
	server.Handler = handler(host, secret, func() { time.AfterFunc(300*time.Millisecond, cancel) })
	p.server, p.page = server, page
	go func() {
		<-setupCtx.Done()
		server.Close()
		status.setPair("")
		p.mu.Lock()
		if p.server == server {
			p.server, p.stop = nil, nil
		}
		p.mu.Unlock()
		close(done)
	}()
	go func() { server.Serve(listener); cancel() }()
	return nil
}

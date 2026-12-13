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
	"os"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/qr"
)

// The phone setup page's port, and the file the Q2's QR screen reads.
const (
	pairingPort   = "8888"
	pairStateFile = "/tmp/q2-snapify.state"
)

type phoneSetup struct {
	mu     sync.Mutex
	server *http.Server
	stop   context.CancelFunc
	done   chan struct{}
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

func (p *phoneSetup) active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.server != nil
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

func setupHandler(host, secret string, save func(string, string, string) error, completed func()) http.Handler {
	var mu sync.Mutex
	used, wrong := false, 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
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
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, setupForm)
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
			http.Error(w, "Enter a valid Encore WebSocket address and control token.", http.StatusBadRequest)
			return
		}
		server, err := serverAddress(server)
		if err != nil {
			http.Error(w, "Enter a valid Snapcast host and audio port.", http.StatusBadRequest)
			return
		}
		if err := save(endpoint, token, server); err != nil {
			http.Error(w, "Could not save setup. Check the Q2 and try again.", http.StatusServiceUnavailable)
			return
		}
		used = true
		fmt.Fprintln(w, "Saved. Open Snapify on your Q2 and play a song.")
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

func (p *phoneSetup) start(ctx context.Context, save func(string, string, string) error) error {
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
	link := (&url.URL{Scheme: "http", Host: host, Path: "/setup/" + secret}).String()
	code, err := qr.Encode([]byte(link))
	if err != nil {
		listener.Close()
		return err
	}
	if err := atomicWrite(pairStateFile, []byte(fmt.Sprintf("addr=%s\nqrsize=%d\nqr=%s\npin=%s\nnote=Scan with a phone, or enter the address and PIN in the server setup script. Expires in 5 minutes.\n", host, code.Size, code.Hex(), secret))); err != nil {
		listener.Close()
		return err
	}
	setupCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	p.stop = cancel
	p.done = make(chan struct{})
	done := p.done
	server := &http.Server{ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	server.Handler = setupHandler(host, secret, save, func() { time.AfterFunc(300*time.Millisecond, cancel) })
	p.server = server
	go func() {
		<-setupCtx.Done()
		server.Close()
		os.Remove(pairStateFile)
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

const setupForm = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Snapify setup</title>
<style>body{font:17px system-ui;max-width:32rem;margin:3rem auto;padding:0 1.2rem;background:#141819;color:#f3f5f3}label{display:block;margin:1.3rem 0 .4rem}input,button{box-sizing:border-box;width:100%;font:inherit;padding:.8rem;border-radius:.5rem;border:1px solid #737e79}button{margin-top:1.5rem;background:#c1e9b9;color:#172215;font-weight:600}p{line-height:1.5}</style>
<h1>Connect your Q2</h1><p>Use your own Encore server and control token. The token is saved in Q2 Vault, or on the card until Vault is installed. This one-use form expires after five minutes.</p>
<form method="post" autocomplete="off"><label for="encore">Encore WebSocket</label><input id="encore" name="encore" type="text" placeholder="wss://encore.example/" required maxlength="2048" spellcheck="false">
<label for="token">Encore control token</label><input id="token" name="token" type="password" autocomplete="new-password" required maxlength="2048">
<label for="snapcast">Snapcast audio address (optional)</label><input id="snapcast" name="snapcast" type="text" placeholder="Blank: audio through Encore" maxlength="255" spellcheck="false">
<button>Save to Q2</button></form><p>Open this page only on your trusted local Wi-Fi. No account details are sent to a third-party website.</p></html>`

package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// caTransport trusts the system roots plus the card's cacert.pem: the Q2 has
// no CA bundle of its own.
func caTransport(dir string) (*http.Transport, error) {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if data, err := os.ReadFile(filepath.Join(dir, "cacert.pem")); err == nil {
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid CA certificates")
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return transport, nil
}

// newHTTPClient is Snapify's client for Encore, artwork and Snapcast: it trusts the card's
// CA bundle and doesn't follow redirects.
func newHTTPClient(dir string) (*http.Client, error) {
	transport, err := caTransport(dir)
	if err != nil {
		return nil, err
	}
	return &http.Client{Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

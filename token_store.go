package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/js-surya/q2-snapify/internal/vault"
)

// vaultMu guards the app's one Vault secret, which every tokenStore reads, changes and writes back.
var vaultMu sync.Mutex

// tokenStore keeps a token (the Encore control token, or Spotify's for the web sign-in) in Q2 Vault, sealed, when Vault answers. Without one
// (not installed, not running, or a socket root doesn't own) it keeps the token in a plain file on
// the card instead, and moves it into Vault, removing the file, once Vault answers. A token is
// never sent to a socket root doesn't own.
type tokenStore struct {
	plain string
	key   string // its name in the Vault secret; empty is the Encore control token's
	get   func() ([]byte, error)
	put   func([]byte) error
}

var encoreTokens = tokenStore{plain: "/mnt/mmc/.snapify/encore-token", get: vault.Get, put: vault.Put}

// fallsBack reports a Vault error that means "keep the token on the card": no Vault now, or a
// socket that isn't Vault's. Other errors (refused, card away, too large) are real failures.
func fallsBack(err error) bool {
	return errors.Is(err, vault.ErrNoVault) || errors.Is(err, vault.ErrNotVault) || errors.Is(err, vault.ErrUnavailable)
}

// errVaultDown: Vault is installed but not answering, so the token is most likely sealed there.
// Saying "sign in again" sent a user to sign in while Vault only hadn't started (Q2 Pod listed
// no more than 64 card apps, and Vault was past them). Encore and browsing ask again on their own.
var errVaultDown = errors.New("Vault isn't running. Open Library → Vault on the Q2.")

// vaultInstalled is whether the Vault card app is on the card; a hook for tests.
var vaultInstalled = func() bool {
	_, err := os.Stat(vault.Installed)
	return err == nil
}

func (s tokenStore) name() string {
	if s.key == "" {
		return "encore_token"
	}
	return s.key
}

func (s tokenStore) missing() error {
	if s.key == "" {
		return errors.New("Save the Encore control token in Snapify → Settings → Server")
	}
	return errors.New("Sign in to Spotify again")
}

// in is the token in a Vault secret, empty when it isn't there.
func (s tokenStore) in(secret []byte) string {
	var data map[string]json.RawMessage
	var token string
	if json.Unmarshal(secret, &data) == nil {
		json.Unmarshal(data[s.name()], &token)
	}
	return token
}

// vaultPut adds token to the app's Vault secret, keeping what else is there; an empty one is taken out.
func (s tokenStore) vaultPut(token string) error {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	data := map[string]json.RawMessage{}
	b, err := s.get()
	switch {
	case err == nil:
		if json.Unmarshal(b, &data) != nil {
			return errors.New("Could not read Vault settings")
		}
	case !errors.Is(err, vault.ErrNone):
		return err
	}
	if token == "" {
		if _, there := data[s.name()]; !there {
			return nil
		}
		delete(data, s.name())
	} else {
		data[s.name()], _ = json.Marshal(token)
	}
	b, _ = json.Marshal(data)
	return s.put(b)
}

func (s tokenStore) save(token string) error {
	err := s.vaultPut(token)
	if err == nil {
		os.Remove(s.plain)
		return nil
	}
	if !fallsBack(err) {
		return err
	}
	tmp := s.plain + ".tmp"
	if err := os.WriteFile(tmp, []byte(token), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, s.plain)
}

// remove forgets the token, on the card and in Vault.
func (s tokenStore) remove() error {
	if err := os.Remove(s.plain); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.vaultPut(""); err != nil && !fallsBack(err) {
		return err
	}
	return nil
}

// read returns the token and whether Vault holds it. A plain token is moved into Vault when Vault
// answers; until then it is read from the card.
func (s tokenStore) read() (string, bool, error) {
	if b, err := os.ReadFile(s.plain); err == nil {
		token := strings.TrimSpace(string(b))
		if token == "" {
			return "", false, s.missing()
		}
		if err := s.vaultPut(token); err == nil {
			os.Remove(s.plain)
			return token, true, nil
		}
		return token, false, nil
	}
	b, err := s.get()
	if (errors.Is(err, vault.ErrNoVault) || errors.Is(err, vault.ErrUnavailable)) && vaultInstalled() {
		return "", false, errVaultDown
	}
	if err != nil || s.in(b) == "" {
		return "", false, s.missing()
	}
	return s.in(b), true, nil
}

// where says where the token is for Settings: the plain file, Vault, or nowhere. Vault gets a
// second to answer, so a stuck Vault can't hold up the page; then the token is taken as there.
func (s tokenStore) where() string {
	if _, err := os.Stat(s.plain); err == nil {
		return "On the card, unencrypted: install Vault to seal it"
	}
	saved := make(chan string, 1)
	go func() {
		b, err := s.get()
		switch {
		case (errors.Is(err, vault.ErrNoVault) || errors.Is(err, vault.ErrUnavailable)) && vaultInstalled():
			saved <- "Vault isn't running"
		case err != nil || s.in(b) == "":
			saved <- "Not set"
		default:
			saved <- "Stored in Vault"
		}
	}()
	select {
	case where := <-saved:
		return where
	case <-time.After(time.Second):
	}
	return "Stored in Vault"
}

// moveIntoVault moves a plain token into Vault every interval, so a Vault installed after setup
// takes it without waiting for Encore to reconnect.
func (s tokenStore) moveIntoVault(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := os.Stat(s.plain); err == nil {
				s.read()
			}
		}
	}
}

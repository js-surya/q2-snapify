package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/js-surya/q2-snapify/internal/vault"
)

// fakeVault is the Vault's answers: err for every call while set, else the stored secret.
type fakeVault struct {
	secret []byte
	err    error
}

func (f *fakeVault) store(dir string) tokenStore {
	return tokenStore{
		plain: filepath.Join(dir, "encore-token"),
		get: func() ([]byte, error) {
			if f.err != nil {
				return nil, f.err
			}
			if f.secret == nil {
				return nil, vault.ErrNone
			}
			return f.secret, nil
		},
		put: func(b []byte) error {
			if f.err != nil {
				return f.err
			}
			f.secret = b
			return nil
		},
	}
}

func (f *fakeVault) token(t *testing.T) string {
	var s struct {
		Token string `json:"encore_token"`
	}
	json.Unmarshal(f.secret, &s)
	return s.Token
}

func TestTokenGoesToVaultWhenThere(t *testing.T) {
	v := &fakeVault{secret: []byte(`{"spotify":"x"}`)}
	s := v.store(t.TempDir())
	if err := s.save("tok"); err != nil {
		t.Fatal(err)
	}
	if v.token(t) != "tok" || !json.Valid(v.secret) || string(v.secret) == `{"encore_token":"tok"}` {
		t.Fatalf("Vault holds %s: the token, beside what was there", v.secret)
	}
	if _, err := os.Stat(s.plain); err == nil {
		t.Fatal("a plain copy was written beside Vault's")
	}
	if got, inVault, err := s.read(); err != nil || got != "tok" || !inVault {
		t.Fatalf("read = %q %v %v", got, inVault, err)
	}
}

func TestTokenIsPlainWithoutVaultAndMovesInLater(t *testing.T) {
	v := &fakeVault{err: vault.ErrNoVault}
	s := v.store(t.TempDir())
	if err := s.save("tok"); err != nil {
		t.Fatal("no Vault: the token is saved on the card:", err)
	}
	if b, err := os.ReadFile(s.plain); err != nil || string(b) != "tok" {
		t.Fatalf("plain file = %q %v", b, err)
	}
	if got, inVault, err := s.read(); err != nil || got != "tok" || inVault {
		t.Fatalf("read without Vault = %q %v %v", got, inVault, err)
	}
	// Vault installed later: the next read moves the token in and removes the plain file.
	v.err = nil
	if got, inVault, err := s.read(); err != nil || got != "tok" || !inVault {
		t.Fatalf("read after Vault came = %q %v %v", got, inVault, err)
	}
	if v.token(t) != "tok" {
		t.Fatal("the token wasn't moved into Vault")
	}
	if _, err := os.Stat(s.plain); err == nil {
		t.Fatal("the plain file stays after the move")
	}
}

func TestTokenNeverMovesToASocketThatIsntVault(t *testing.T) {
	v := &fakeVault{err: vault.ErrNotVault}
	s := v.store(t.TempDir())
	if err := s.save("tok"); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.read(); err != nil || got != "tok" {
		t.Fatalf("read = %q %v", got, err)
	}
	if v.secret != nil {
		t.Fatal("the token was sent to a socket root doesn't own")
	}
	if _, err := os.Stat(s.plain); err != nil {
		t.Fatal("the plain file must stay:", err)
	}
}

func TestTokenSaveFailsOnRealVaultErrors(t *testing.T) {
	v := &fakeVault{err: vault.ErrRefused}
	s := v.store(t.TempDir())
	if err := s.save("tok"); err == nil {
		t.Fatal("a refused Vault save was hidden")
	}
	if _, err := os.Stat(s.plain); err == nil {
		t.Fatal("a refused save fell back to plain text")
	}
}

func TestNoTokenSaved(t *testing.T) {
	v := &fakeVault{}
	if _, _, err := v.store(t.TempDir()).read(); err == nil {
		t.Fatal("no token read as a token")
	}
}

func TestTokenWhereNamesThePlainFile(t *testing.T) {
	v := &fakeVault{err: vault.ErrNoVault}
	s := v.store(t.TempDir())
	s.save("tok")
	if s.where() != "On the card, unencrypted: install Vault to seal it" {
		t.Fatal(s.where())
	}
}

func TestTokenWhereSaysNotSetWithoutAToken(t *testing.T) {
	for name, v := range map[string]*fakeVault{
		"no Vault":           {err: vault.ErrNoVault},
		"Vault, no secret":   {},
		"Vault, other token": {secret: []byte(`{"other":"x"}`)},
	} {
		if got := v.store(t.TempDir()).where(); got != "Not set" {
			t.Errorf("%s: %q", name, got)
		}
	}
	v := &fakeVault{secret: []byte(`{"encore_token":"tok"}`)}
	if got := v.store(t.TempDir()).where(); got != "Stored in Vault" {
		t.Fatal(got)
	}
}

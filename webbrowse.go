package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
	"github.com/js-surya/q2-snapify/internal/spotweb"
)

// Snapify can browse without the Spotify card app: the user makes an app of their own on Spotify's
// developer site, signs in once from a phone, and Snapify lists and searches through Spotify's Web
// API with it. Playback is Encore's either way.

const (
	webTimeout = 12 * time.Second // the firmware gives up on a page after 15
	webSignIn  = 180 * 24 * time.Hour
	webWarn    = 14 * 24 * time.Hour
	webMixed   = 3 // rows of each kind on the mixed search page
)

// webOn is whether a web sign-in is there to browse with. The page and the catalog helper, which
// stays stopped meanwhile, read it without asking Settings.
var webOn atomic.Bool

// webUntil is when Spotify ends that sign-in, in Unix seconds; the menu warns webWarn before.
var webUntil atomic.Int64

func (s settings) shareWeb() {
	webUntil.Store(s.webEnds().Unix())
	webOn.Store(s.webSignedIn())
}

var spotifyTokens = tokenStore{plain: "/mnt/mmc/.snapify/spotify-token", key: "spotify_refresh",
	get: encoreTokens.get, put: encoreTokens.put}

// webBrowser is the web sign-in and the client that browses with it. settings reads settings.json
// and update changes it.
type webBrowser struct {
	client   *spotweb.Client
	auth     spotweb.Auth
	tokens   tokenStore
	settings func() (settings, error)
	update   func(func(*settings)) error

	mu     sync.Mutex // the access token; held while refreshing, so one refresh runs at a time
	access string
	until  time.Time

	seenMu sync.Mutex
	term   string
	seen   map[string]int
}

func newWebBrowser(c *http.Client, tokens tokenStore, read func() (settings, error), update func(func(*settings)) error) *webBrowser {
	w := &webBrowser{auth: spotweb.Auth{Redirect: webRedirect, HTTP: c}, tokens: tokens, settings: read, update: update}
	w.client = &spotweb.Client{HTTP: c, Token: w.token}
	return w
}

func (s settings) webSignedIn() bool { return s.SpotifyClient != "" && s.SpotifySince != 0 }

// webEnds is when Spotify ends the sign-in: 180 days after it, whatever is refreshed since.
func (s settings) webEnds() time.Time { return time.Unix(s.SpotifySince, 0).Add(webSignIn) }

func (w *webBrowser) authFor(client string) spotweb.Auth {
	a := w.auth
	a.ClientID = client
	return a
}

// token is the access token, refreshed when it is about to end or fresh is set.
func (w *webBrowser) token(ctx context.Context, fresh bool) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !fresh && w.access != "" && time.Now().Before(w.until) {
		return w.access, nil
	}
	s, err := w.settings()
	if err != nil {
		return "", err
	}
	refresh, _, err := w.tokens.read()
	if err != nil {
		return "", err
	}
	t, err := w.authFor(s.SpotifyClient).Refresh(ctx, refresh)
	if errors.Is(err, spotweb.ErrSignedOut) {
		w.access = ""
		webOn.Store(false)
		w.update(func(s *settings) { s.SpotifySince = 0 })
	}
	if err != nil {
		return "", err
	}
	// A new refresh token ends the old one: keep it before anything uses the access token.
	if t.Refresh != refresh {
		if err := w.tokens.save(t.Refresh); err != nil {
			return "", err
		}
	}
	w.keep(t)
	return w.access, nil
}

func (w *webBrowser) keep(t spotweb.Tokens) {
	w.access, w.until = t.Access, time.Now().Add(t.Lifetime-time.Minute)
}

// signIn finishes a sign-in with the code Spotify returned.
func (w *webBrowser) signIn(ctx context.Context, client, code, verifier string) error {
	t, err := w.authFor(client).Exchange(ctx, code, verifier)
	if errors.Is(err, spotweb.ErrSignedOut) {
		return errors.New("Spotify didn't accept that code. Tap Sign in again: a code works once, for a few minutes.")
	}
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.tokens.save(t.Refresh); err != nil {
		return err
	}
	var now settings
	if err := w.update(func(s *settings) { s.SpotifyClient, s.SpotifySince = client, time.Now().Unix(); now = *s }); err != nil {
		return err
	}
	w.keep(t)
	now.shareWeb()
	return nil
}

// signOut forgets the sign-in, not the client ID, so signing in again is one tap.
func (w *webBrowser) signOut() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	webOn.Store(false)
	w.access = ""
	if err := w.update(func(s *settings) { s.SpotifySince = 0 }); err != nil {
		return err
	}
	return w.tokens.remove()
}

func webFailure(err error) q2spot.Reply {
	if errors.Is(err, spotweb.ErrBad) {
		return failure("Spotify can't list that")
	}
	return failure(err.Error())
}

// browse answers a listing op. A search with the term alone is the mixed page: a "section" row
// for each kind's name, its first results, and a "more" row that opens the rest.
func (w *webBrowser) browse(ctx context.Context, op string, args []string) q2spot.Reply {
	ctx, cancel := context.WithTimeout(ctx, webTimeout)
	defer cancel()
	if op == "search" && len(args) == 1 {
		sections, err := w.client.SearchAll(ctx, args[0], webMixed)
		if err != nil {
			return webFailure(err)
		}
		var rows []q2spot.Row
		for _, s := range sections {
			name := strings.ToUpper(s.Kind[:1]) + s.Kind[1:]
			rows = append(rows, q2spot.Row{Kind: "section", Title: name})
			rows = append(rows, s.Rows...)
			if s.More {
				rows = append(rows, q2spot.Row{Kind: "more", URI: s.Kind + "\t" + args[0], Title: "More " + s.Kind + "…"})
			}
		}
		if len(rows) == 0 {
			rows = append(rows, info("No results", args[0]))
		}
		return reply(rows...)
	}
	p, err := w.client.Browse(ctx, op, args)
	if err != nil {
		return webFailure(err)
	}
	if op == "search" {
		from := 0
		if len(args) > 2 {
			from, _ = strconv.Atoi(args[2])
		}
		p.Rows = w.unseen(args[0]+"\t"+args[1], from, p.Rows)
	}
	return q2spot.Reply{Status: "ok", Cursor: p.Cursor, Rows: p.Rows}
}

// unseen drops the rows an earlier page of the same search had: Spotify repeats a few. A page
// asked again keeps its own.
func (w *webBrowser) unseen(term string, from int, rows []q2spot.Row) []q2spot.Row {
	w.seenMu.Lock()
	defer w.seenMu.Unlock()
	if term != w.term || from == 0 {
		w.term, w.seen = term, map[string]int{}
	}
	var kept []q2spot.Row
	for _, r := range rows {
		if at, ok := w.seen[r.URI]; ok && at < from {
			continue
		}
		w.seen[r.URI] = from
		kept = append(kept, r)
	}
	if len(kept) == 0 {
		return rows // an empty page would look like the end
	}
	return kept
}

// playWeb starts a track without the Spotify card app. Soloist starts a whole list only at its
// first track, so from another one, or shuffled, Spotify starts it there. If it can't, the track
// plays alone. Nothing is added to Soloist's queue: that has no clear, so what is left in it would
// play before whatever is started next.
func (e *encoreClient) playWeb(ctx context.Context, list, position, track string) q2spot.Reply {
	e.mu.Lock()
	shuffle := e.shuffle
	e.mu.Unlock()
	turn := e.shuffleTurn.Add(1)
	uri := track
	at, err := strconv.Atoi(position)
	switch {
	case err != nil || (list != spotweb.LikedContext && !spotifyURI(list)):
	case at == 0 && !shuffle && list != spotweb.LikedContext:
		uri = list
	case e.becomeActive(ctx):
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := e.web.client.Play(ctx, list, at)
		cancel()
		if err == nil {
			go e.keepShuffle(context.WithoutCancel(ctx), shuffle, turn)
			return reply()
		}
		log.Printf("Spotify did not start the list: %v", err)
	}
	if err := e.command(ctx, "play", map[string]any{"uri": uri}); err != nil {
		return failure(err.Error())
	}
	go e.keepShuffle(context.WithoutCancel(ctx), shuffle, turn)
	return reply()
}

// keepShuffle puts shuffle back to on if the list just started changes it: Spotify may bring back
// an older setting with a new list. It looks for a few seconds and corrects once; another
// play, or shuffle pressed on the Q2, ends it.
func (e *encoreClient) keepShuffle(ctx context.Context, on bool, turn int64) {
	for range 40 {
		time.Sleep(100 * time.Millisecond)
		if e.shuffleTurn.Load() != turn {
			return
		}
		e.mu.Lock()
		changed := e.shuffle != on
		e.mu.Unlock()
		if changed {
			e.command(ctx, "set_shuffle", map[string]any{"enabled": on})
			return
		}
	}
}

// becomeActive makes Encore the account's active speaker, where Spotify's own play command goes.
func (e *encoreClient) becomeActive(ctx context.Context) bool {
	active := func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.active
	}
	if active() {
		return true
	}
	if e.command(ctx, "activate", nil) != nil {
		return false
	}
	for range 60 {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
		if active() {
			return true
		}
	}
	return false
}

// routeWeb answers Snapify's page while a web sign-in is there: the same menu, the mixed search,
// and an Account page that is Snapify's own.
func routeWeb(op string, args []string, setup, browse func(string, []string) q2spot.Reply, nowPlaying bool) q2spot.Reply {
	switch {
	case op == "account":
		return setup("web-setup", nil)
	case op == "search" && len(args) == 1 && !strings.Contains(args[0], "\t"):
		r := browse(op, args)
		for i, row := range r.Rows {
			if row.Kind == "more" {
				r.Rows[i] = cardItem("list", "search", row.URI, row.Title, "")
			} else {
				r.Rows[i] = cardRow(op, row)
			}
		}
		return r
	}
	r := routeCard(op, args, setup, browse, nowPlaying, true)
	if ends := time.Unix(webUntil.Load(), 0); op == "menu" && r.Status == "ok" && time.Until(ends) < webWarn {
		soon := cardItem("list", "web-setup", "", "Sign in to Spotify again soon", "This sign-in ends "+ends.Format("2 January"))
		r.Rows = append([]q2spot.Row{soon}, r.Rows...)
	}
	return r
}

// webRows is the web sign-in's page, from the menu's Account and from Settings.
func (w *webBrowser) webRows(ctx context.Context, s settings, scanning bool) q2spot.Reply {
	if scanning {
		return q2spot.Reply{Status: "ok", Message: "refresh", Rows: []q2spot.Row{
			{Kind: "remote", Title: "Scan to sign in to Spotify"}, action("phone-cancel", "Cancel sign-in", "")}}
	}
	if !s.webSignedIn() {
		title := "Sign in from your phone"
		if s.SpotifyClient != "" {
			title = "Sign in again"
		}
		return reply(action("web-phone", title, ""),
			info("Browse without the Spotify card app", "Uses a free app you make on Spotify's site"))
	}
	ctx, cancel := context.WithTimeout(ctx, webTimeout)
	defer cancel()
	name, err := w.client.Account(ctx)
	if err != nil {
		name = err.Error()
	}
	return reply(info("Signed in as", name), info("Signed in until", s.webEnds().Format("2 January 2006")),
		action("web-phone", "Sign in again", ""), action("web-signout", "Sign out", ""),
		info("Music data from Spotify", ""))
}

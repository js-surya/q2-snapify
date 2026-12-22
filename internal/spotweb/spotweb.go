// Package spotweb browses a Spotify account through Spotify's Web API with the user's own app,
// in the rows the Spotify card app's catalog helper returns (q2-librespot src/q2browse.rs), so
// Snapify can list and search without that app. The sound is Encore's; Play only tells Spotify
// where in a list to start.
package spotweb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/js-surya/q2-snapify/internal/q2spot"
)

const (
	apiURL    = "https://api.spotify.com/v1"
	pageSize  = 50   // a Q2SPOT/1 reply's most rows, and the Web API's most per request
	smallPage = 10   // Spotify's limit for a personal app's search and an artist's albums
	searchEnd = 1000 // Spotify searches no further
	maxBody   = 1 << 20
	// LikedContext is the context of Liked Songs' rows: not an address Spotify plays, a name
	// for the list a row came from.
	LikedContext = "spotify:collection"
)

var (
	ErrBad       = errors.New("spotweb: bad request")
	ErrQuota     = errors.New("Spotify's daily limit for your app is used up. Try again later.")
	errOffline   = errors.New("Could not reach Spotify. Check the Wi-Fi.")
	ErrSignedOut = errors.New("Sign in to Spotify again")
	// ErrRefused: Spotify won't let the app read a playlist. Since November 2024 it
	// answers 404 for every list Spotify makes, such as Daily Mix or Discover Weekly.
	ErrRefused = errors.New("Spotify blocks this list for your app")
)

// Client asks the Web API. Token returns the access token, a new one when fresh is set (the
// last was refused).
type Client struct {
	HTTP  *http.Client
	API   string
	Token func(ctx context.Context, fresh bool) (string, error)
	Sleep func(time.Duration)
}

// Page is one reply's rows and the cursor of the next, empty at the end.
type Page struct {
	Rows   []q2spot.Row
	Cursor string
}

// Section is one kind's first rows on the mixed search page; More is whether Spotify has others.
type Section struct {
	Kind string // tracks, albums, artists or playlists
	Rows []q2spot.Row
	More bool
}

type named struct{ Name string }

type entity struct {
	URI     string
	Name    string
	Artists []named
	Owner   struct {
		Name string `json:"display_name"`
	}
}

type listing struct {
	Total int
	Items []json.RawMessage
}

func (e entity) by() string {
	names := make([]string, 0, len(e.Artists))
	for _, a := range e.Artists {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

func (e entity) row(kind string) q2spot.Row {
	r := q2spot.Row{Kind: kind, URI: e.URI, Title: e.Name}
	switch kind {
	case "track", "album":
		r.Subtitle = e.by()
	case "playlist":
		r.Subtitle = e.Owner.Name
	}
	return r
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path+"?"+query.Encode(), nil, out)
}

// Play starts list on the account's active speaker, from its track at position. Liked Songs is no
// list Spotify starts, so its page from there is played: the track and up to 49 after it.
func (c *Client) Play(ctx context.Context, list string, position int) error {
	body := map[string]any{"context_uri": list, "offset": map[string]int{"position": position}}
	if list == LikedContext {
		p, err := c.Browse(ctx, "liked", []string{strconv.Itoa(position)})
		if err != nil {
			return err
		}
		uris := make([]string, 0, len(p.Rows))
		for _, r := range p.Rows {
			uris = append(uris, r.URI)
		}
		// With shuffle on, the offset is what makes the chosen track the first.
		body = map[string]any{"uris": uris, "offset": map[string]int{"position": 0}}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, "/me/player/play", b, nil)
}

// do asks for path and reads the answer's JSON into out, if any: one new token after a 401, a few
// tries on a rate limit.
func (c *Client) do(ctx context.Context, method, path string, send []byte, out any) error {
	base := c.API
	if base == "" {
		base = apiURL
	}
	fresh := false
	for try := 0; ; try++ {
		token, err := c.Token(ctx, fresh)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(send))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if send != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return errOffline // not err: it holds the address, search term and all
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		resp.Body.Close()
		if err != nil {
			return err
		}
		switch {
		case resp.StatusCode/100 == 2 && out == nil:
			return nil
		case resp.StatusCode == http.StatusOK:
			return json.Unmarshal(body, out)
		case resp.StatusCode == http.StatusUnauthorized && !fresh:
			fresh = true
		case resp.StatusCode == http.StatusUnauthorized:
			return ErrSignedOut
		case method == http.MethodGet && strings.HasPrefix(path, "/playlists/") && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound):
			return ErrRefused
		case resp.StatusCode == http.StatusTooManyRequests:
			var e struct{ Error struct{ Reason string } }
			json.Unmarshal(body, &e)
			if e.Error.Reason == "QUOTA_EXCEEDED" {
				return ErrQuota
			}
			if try >= 2 {
				return errors.New("Spotify is busy. Try again in a moment.")
			}
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			if wait > 5 {
				return errors.New("Spotify is busy. Try again in a minute.")
			}
			c.sleep(ctx, time.Duration(max(wait, 1))*time.Second)
		default:
			return fmt.Errorf("Spotify answered %d", resp.StatusCode)
		}
	}
}

func (c *Client) sleep(ctx context.Context, d time.Duration) {
	if c.Sleep != nil {
		c.Sleep(d)
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func paged(from, size int) url.Values {
	return url.Values{"limit": {strconv.Itoa(size)}, "offset": {strconv.Itoa(from)}}
}

// next is the cursor after got items from from, of total.
func next(from, got, total int) string {
	if end := from + got; got > 0 && end < total {
		return strconv.Itoa(end)
	}
	return ""
}

// rows makes a page of l's items: pick reads one, nil for an item that isn't listed. In a list
// with a context a row is positioned by its index there, as Spotify counts it.
func rows(l listing, from int, kind, context string, pick func(json.RawMessage) *entity) Page {
	p := Page{Cursor: next(from, len(l.Items), l.Total)}
	for i, raw := range l.Items {
		e := pick(raw)
		if e == nil || !strings.HasPrefix(e.URI, "spotify:"+kind+":") {
			continue
		}
		r := e.row(kind)
		if context != "" {
			r.Context, r.Position = context, strconv.Itoa(from+i)
		}
		p.Rows = append(p.Rows, r)
	}
	return p
}

func plain(raw json.RawMessage) *entity {
	var e *entity
	json.Unmarshal(raw, &e)
	return e
}

// under reads an item wrapped in one of keys: a saved item's "track" or "album", a playlist
// entry's "item" (or "track", its name before February 2026).
func under(keys ...string) func(json.RawMessage) *entity {
	return func(raw json.RawMessage) *entity {
		var m map[string]*entity
		json.Unmarshal(raw, &m)
		for _, k := range keys {
			if m[k] != nil {
				return m[k]
			}
		}
		return nil
	}
}

func id(uri, kind string) (string, error) {
	v, ok := strings.CutPrefix(uri, "spotify:"+kind+":")
	if !ok || v == "" || strings.ContainsAny(v, "/?#%: ") {
		return "", ErrBad
	}
	return v, nil
}

func (c *Client) list(ctx context.Context, path string, q url.Values, from int, kind, context string, pick func(json.RawMessage) *entity) (Page, error) {
	var l listing
	if err := c.get(ctx, path, q, &l); err != nil {
		return Page{}, err
	}
	return rows(l, from, kind, context, pick), nil
}

var searchKinds = map[string]string{"tracks": "track", "albums": "album", "artists": "artist", "playlists": "playlist"}

// Browse answers one of the catalog helper's listing ops; args end with the cursor, as the
// firmware sends them.
func (c *Client) Browse(ctx context.Context, op string, args []string) (Page, error) {
	arg := func(n int) string {
		if n < len(args) {
			return args[n]
		}
		return ""
	}
	offset := func(n int) (int, error) {
		if arg(n) == "" {
			return 0, nil
		}
		v, err := strconv.Atoi(arg(n))
		if err != nil || v < 0 {
			return 0, ErrBad
		}
		return v, nil
	}
	switch op {
	case "liked", "playlists", "albums":
		from, err := offset(0)
		if err != nil {
			return Page{}, err
		}
		switch op {
		case "liked":
			return c.list(ctx, "/me/tracks", paged(from, pageSize), from, "track", LikedContext, under("track"))
		case "playlists":
			return c.list(ctx, "/me/playlists", paged(from, pageSize), from, "playlist", "", plain)
		}
		return c.list(ctx, "/me/albums", paged(from, pageSize), from, "album", "", under("album"))
	case "playlist", "album", "artist":
		v, err := id(arg(0), op)
		if err != nil {
			return Page{}, err
		}
		from, err := offset(1)
		if err != nil {
			return Page{}, err
		}
		switch op {
		case "playlist":
			return c.list(ctx, "/playlists/"+v+"/items", paged(from, pageSize), from, "track", arg(0), under("item", "track"))
		case "album":
			return c.list(ctx, "/albums/"+v+"/tracks", paged(from, pageSize), from, "track", arg(0), plain)
		}
		q := paged(from, smallPage)
		q.Set("include_groups", "album,single")
		return c.list(ctx, "/artists/"+v+"/albums", q, from, "album", "", plain)
	case "artists":
		q := url.Values{"type": {"artist"}, "limit": {strconv.Itoa(pageSize)}}
		if arg(0) != "" {
			q.Set("after", arg(0))
		}
		var out struct {
			Artists struct {
				Items   []json.RawMessage
				Cursors struct{ After string }
			}
		}
		if err := c.get(ctx, "/me/following", q, &out); err != nil {
			return Page{}, err
		}
		p := rows(listing{Items: out.Artists.Items}, 0, "artist", "", plain)
		p.Cursor = out.Artists.Cursors.After
		return p, nil
	case "search":
		kind, term := searchKinds[arg(0)], arg(1)
		from, err := offset(2)
		if kind == "" || term == "" || err != nil {
			return Page{}, ErrBad
		}
		q := paged(from, smallPage)
		q.Set("q", term)
		q.Set("type", kind)
		var out map[string]listing
		if err := c.get(ctx, "/search", q, &out); err != nil {
			return Page{}, err
		}
		// The total is a guess that grows page by page: a full page means there may be more.
		l := out[arg(0)]
		p := rows(l, from, kind, "", plain)
		p.Cursor = ""
		if end := from + len(l.Items); len(l.Items) == smallPage && end < searchEnd {
			p.Cursor = strconv.Itoa(end)
		}
		return p, nil
	}
	return Page{}, ErrBad
}

// SearchAll is the mixed search page: every kind in one request, at most show rows of each.
// Kinds with no result are left out; an artist named as the term leads.
func (c *Client) SearchAll(ctx context.Context, term string, show int) ([]Section, error) {
	if term == "" {
		return nil, ErrBad
	}
	q := paged(0, smallPage)
	q.Set("q", term)
	q.Set("type", "track,album,artist,playlist")
	var out map[string]listing
	if err := c.get(ctx, "/search", q, &out); err != nil {
		return nil, err
	}
	order := []string{"tracks", "artists", "albums", "playlists"}
	if first := plain(firstOf(out["artists"].Items)); first != nil && strings.EqualFold(first.Name, term) {
		order = []string{"artists", "tracks", "albums", "playlists"}
	}
	var sections []Section
	for _, kind := range order {
		l := out[kind]
		p := rows(l, 0, searchKinds[kind], "", plain)
		if len(p.Rows) == 0 {
			continue
		}
		shown := p.Rows[:min(show, len(p.Rows))]
		sections = append(sections, Section{Kind: kind, Rows: shown, More: l.Total > len(shown)})
	}
	return sections, nil
}

func firstOf(items []json.RawMessage) json.RawMessage {
	if len(items) == 0 {
		return json.RawMessage("null")
	}
	return items[0]
}

// Account is the signed-in account's name.
func (c *Client) Account(ctx context.Context) (string, error) {
	var me struct {
		Name string `json:"display_name"`
		ID   string
	}
	if err := c.get(ctx, "/me", nil, &me); err != nil {
		return "", err
	}
	if me.Name != "" {
		return me.Name, nil
	}
	return me.ID, nil
}

# Snapify route 2: browsing with the user's own Spotify app

Status: built on the local branch `web-browse`, uncommitted, run on one Q2 (2026-12-21).
Not for release docs.

## As built (2026-12-21)

This replaces anything below that disagrees.

- **Files.** `internal/spotweb` (the client), `webbrowse.go` (tokens, lists,
  playing, the Account page), `websetup.go` (the phone page),
  `relay/callback.html` (the return page, not published yet).
- **Return address.** `https://js-surya.github.io/q2-snapify/callback`, only.
  The file is `callback.html`, not a folder, so Pages should serve the address
  without a redirect that could drop the query. Check that after publishing.
- **Session.** The sign-in has its own 20-minute session at `/spotify/<PIN>`.
  The Encore form at `/setup/<PIN>` is unchanged for the server script. One
  session at a time: starting one closes the other.
- **Playing from the middle of a list.** `add_to_queue` is out. Tried on
  the Q2: queued tracks stay through later plays, ahead of whatever is started
  next, and Soloist has no command to clear them. `play` takes no offset. So
  the Web API's `PUT /me/player/play` starts the list at the track (one more
  scope, `user-modify-playback-state`), after Encore is made the active
  speaker. Tried from a Mac on the real account: a playlist with an offset
  works and adds nothing to the queue. Liked Songs as a context answers 204 and
  does nothing, so the track and up to 49 after it are sent as `uris`. If
  Spotify refuses, the chosen track plays alone.
- **Tried on a Q2:** sign-in from an iPhone (HTTPS to HTTP hop worked), lists,
  playing. Snapify 15 to 21 MB; the helper (12 to 14 MB) stopped.
- **Shuffle.** `uris` needs an offset, or shuffle picks the first song. Spotify
  sometimes brings back an older shuffle setting with a new list, so Snapify
  puts the user's back, once, within 4 s (`keepShuffle`).
- **Tried on the Q2 with the final build:** five starts (Liked Songs and a
  playlist, shuffle on and off, from the top and mid-list) each began at the
  chosen song, kept shuffle, and left nothing queued; starting while a Mac was
  the active speaker moved playback to Encore. Peak 17 MB in that run.
- **Status file.** The player overwrote the QR code's lines within a second (in
  q2-v0.4 too); `statefile.go` now writes both.
- **The helper** does not run while a web sign-in is stored.
- **Limits seen on the real account.** `/search` and an artist's albums take
  at most 10 per page; the other lists take 50. Search totals change from page
  to page, so paging goes on while pages are full, up to 1000. Search pages
  repeat a few rows; Snapify drops them. A refresh returned no new token.
- **App icon** stays Snapify's own. The Account page says "Music data from
  Spotify". No Spotify logo.
- **Still to check:** the HTTPS-to-HTTP hop in Android Chrome.

## Changes since the first draft (same day)

These replace anything below that disagrees.

- **Web route first.** If a web sign-in is stored, Snapify browses with it
  and does not start or wait for the Spotify app's helper.
- **No player permission (reversed, see "As built").** For a start in the middle of a list, Snapify
  plays the chosen track through Encore and queues the rest of the page it
  already holds. Three read scopes only. `PUT /me/player/play` is not used.
- **Mixed search.** One request, `GET /search?type=track,album,artist,playlist&limit=10`,
  shown as one page with a "More…" row per kind. `cardBrowse` changes: its
  one-argument `search` case must ask the backend instead of listing the four
  kinds.
- **Sign-in without the failed page.** Spotify accepts an HTTPS return
  address. A small static page (hosted with the project) receives the code
  and sends the browser on to the Q2's setup page; the Q2's local address and
  a one-time secret travel in `state`. PKCE keeps the verifier on the Q2, so
  the code alone is useless. The page forwards only to private or Tailscale
  addresses, and the Q2 checks the secret. Paste-back stays as the fallback
  and accepts a full address or a bare code. To verify: the HTTPS-to-HTTP
  hop in iPhone Safari and Android Chrome.
- **The Q2 setup page is the whole setup.** A link to Spotify's dashboard,
  copy buttons for the app name and return address, one field for the client
  ID, then Sign in. The server script has nothing to do for this route.
- **Signing in again is one tap.** The client ID is remembered; the Q2 shows
  a QR code straight to Sign in. Warn about two weeks ahead; `invalid_grant`
  is the real signal, since the Q2's clock is best-effort.
- **Memory.** The Q2 has 128 MB. Cap the list cache (Liked Songs can be
  thousands), and measure Snapify's memory on the Q2 before claiming it is
  light.
- **Row contract.** Replies are Q2SPOT/1: at most 50 rows, 255 bytes per
  title or subtitle, 64 KB per reply, a cursor for the next page. Route 2
  returns the helper's kinds (`track`, `album`, `artist`, `playlist`) with
  the same `Context` and `Position`, so `cardRow` is unchanged.
- **Branch base.** The release tag q2-v0.4 is on `main`; the checked-out
  branch is an older line with one unreleased commit. Route 2 branches from
  `main`.
- **Spotify icon.** Allowed and asked for by Spotify's guidelines; the app
  name stays Snapify. Placement awaits the owner's choice.

## Why

Snapify's menus, search and artwork come from the Spotify app on the Q2
(the q2-librespot card app). Someone whose Spotify app does not work on the
Q2, or who does not want it installed, cannot browse in Snapify. Route 2 lets
Snapify browse through Spotify's Web API with an app the user registers
themselves. Sound is unchanged: Encore and Soloist on the server, in both
routes.

**Gate.** Nobody has shown that route 1 fails for a "Spotify refused this
account" user. Those accounts still sign in; only track keys are refused, and
browsing needs none. One part of route 1 probably does fail for them:
starting a playlist or album from a track other than the first, or with
shuffle on, has the Spotify app load the track silently before handing over
to Soloist (`context_play.go`), and that load needs the refused key. Single
tracks and whole lists from the top go straight to Encore. Route 2 is
optional work until a real user or the spike below shows route 1 is not
enough.

## Goals

- Snapify browses without the Spotify card app when a client ID is set up.
- Route 1 stays the default and is unchanged for everyone who has it working.
- The Q2 picks the route itself; no extra switch for the user.

## Not goals

- Replacing route 1.
- Playback through the Web API. Play, pause, skip, queue, shuffle and repeat
  stay with Encore.
- Downloads and offline lists (the Spotify app's own features).

## What route 2 has to answer

`encoreClient.browse` already answers `play`, `enqueue`, `skip`, `queue`,
`settings`, `shuffle` and `repeat` itself. Everything else goes to the catalog
helper over its socket today. Route 2 replaces only that last step:

| Snapify row | Web API call (Personal tier, Dec 2026) | Scope |
|---|---|---|
| Liked Songs | `GET /me/tracks` | `user-library-read` |
| Playlists | `GET /me/playlists` | `playlist-read-private` |
| A playlist | `GET /playlists/{id}/items` | `playlist-read-private` |
| Albums | `GET /me/albums` | `user-library-read` |
| An album | `GET /albums/{id}/tracks` | none |
| Artists | `GET /me/following?type=artist` | `user-follow-read` |
| An artist | `GET /artists/{id}/albums` | none |
| Search | `GET /search` | none |
| Account | `GET /me` (name only) | not stated by Spotify; unverified |

Three read-only scopes cover browsing.

**Starting mid-list needs one more thing.** Today `playContext` asks the
Spotify app to prepare the list when the start is not the first track or
shuffle is on. Without the app, route 2 has two choices:

- Web API `PUT /me/player/play` with the list's address and an offset, aimed
  at the Soloist device. This needs the `user-modify-playback-state` scope,
  and its availability for Personal apps is not verified.
- Or start lists from the top only, and play single tracks otherwise.

**Artwork.** Covers are fetched from Spotify's image hosts by address, as
today; the Web API's objects carry those addresses. Menu icons are Snapify's
own files.

## Differences from route 1 the user will see

- **Artist page has no top tracks.** `GET /artists/{id}/top-tracks` was removed
  for Personal apps and has not come back. Route 1 lists top tracks, then
  albums; route 2 can list albums only.
- **Search pages are 10 rows, not 50.** The Personal search limit is 10. The
  firmware passes an offset, so paging still works; each page is one call.
- **Playlists the user does not own may show no tracks.** Spotify's February
  and December 2026 notes disagree on this. If the items come back empty,
  show one "Play" row: Encore already plays a `spotify:playlist:` address as
  a whole.
- **Sign-in lasts 6 months.** Spotify now expires refresh tokens 180 days
  after sign-in, and refreshing does not extend it. Snapify must store the
  sign-in date, warn before it runs out, and offer sign-in again.

## Where it plugs in

`cardBrowse` takes `inner func(op, args) Reply`, and `routeCard` has a
`spotify bool` that today shows "Install Spotify from the App Store" when the
card app is missing. Route 2 is a third backend that returns the same
`q2spot.Row` kinds, so `cardBrowse` and `cardRow` do not change.

Choice at each request:

1. Spotify card app installed and ready: route 1, as today.
2. Else a Web API sign-in is stored: route 2.
3. Else the install message, plus a row "Or browse with your own Spotify app"
   that opens setup.

## Sign-in

The Q2 has no browser, and Spotify accepts only HTTPS or `http://127.0.0.1`
as the return address. The server is usually a headless Pi, so a
`127.0.0.1` return lands in the user's own browser, not on the server. The
flow that works everywhere is PKCE with paste-back, on the Q2's existing
phone setup page (`onboarding.go`):

1. The user creates an app at developer.spotify.com, adds the return address
   `http://127.0.0.1:8888/callback`, and copies the client ID.
2. On the Q2's setup page (opened from the QR code, as today) they paste the
   client ID.
3. The page shows a "Sign in with Spotify" link. After approving, the browser
   ends on a page that fails to load, with `?code=` in its address.
4. They copy that address and paste it into the setup page. The Q2 exchanges
   it for tokens.

Today's setup link works once, and this flow needs two submissions (client
ID, then the pasted address), so the page must stay valid across both.

The verifier and the tokens never leave the Q2. Tokens go in the Vault beside
the Encore token (card file when the Vault is not installed, as today).

Token handling:

- The Q2 is the only refresher. Spotify may return a new refresh token and
  the old one then stops working, so the new one is saved before it is used.
- If power is lost between those two steps, the stored token is dead: the
  user signs in again. Same on `invalid_grant` after 6 months.

The server script's part is small: one question, "Does Spotify on your Q2 sign
in?" If no, it prints the steps above. It holds no Spotify token.

## Limits and errors

- Quota is per developer account, shared by all of that user's apps; numbers
  are not published. Cache each list in memory for the session.
- `429` with `QUOTA_EXCEEDED`: show a message, do not retry. Plain `429`:
  honour `Retry-After`, a few tries.
- Each app allows the owner and five other users, so one app per household
  works.

## Spotify's rules: needs the owner's decision

Route 1 does not go through Spotify's developer platform. Route 2 does, so
Spotify's Developer Policy and design guidelines apply to each user's app:

- Metadata and artwork "must always be accompanied by the Spotify brand":
  the logo, or the icon where there is no room.
- Metadata and artwork must link back to Spotify. The Q2 has no browser and
  no Spotify client, so this probably cannot be met at all.
- Artwork must not be cropped or overlaid.
- Policy III.5 bans products "integrated with streams or any other content
  from another service". Whether Snapify (Web API for lists, Soloist for
  sound) falls under that is a reading, not something this document can
  settle.

The Policy text read is the version effective 7 January 2027.

Snapify's standing rule is no Spotify logo or green. Route 2 as Spotify's
guidelines read would need at least the icon on its pages, and still could
not meet the link-back rule. Each user's own app would carry that. This is a
product decision, and it should be made before any code.

## Alternative checked: browsing through Encore/Soloist

Not possible. Encore passes Soloist's messages through unchanged, and
Soloist's local interface is playback only: `play`, `pause`, `skip_next`,
`skip_prev`, `seek`, `set_volume`, `set_shuffle`, `set_repeat_context`,
`set_repeat_track`, `add_to_queue`, `activate`, `deactivate`, `get_state`,
`get_queue`, `get_auth_state`. It returns details only for the current item,
its list and the queue (10 before, 10 after). There is no library, playlist
contents, search or lookup, and neither hands out a Spotify token.

## Smaller fix worth more than route 2

**Wrong, do not build:** `add_to_queue` fills a queue Snapify cannot clear. See
"As built".

If refused accounts browse fine on route 1 and only mid-list starts fail,
the fix is in `playContext`, not a new route: start the chosen track through
Encore and add the following tracks with `add_to_queue`, with no silent load
by the Spotify app. Costs: the list's own repeat and shuffle rules are lost
for that play, and only a bounded number of following tracks are queued.

## Step 1: a spike, before any build

One short run with a real Spotify app settles five unknowns:

1. The return-address format the dashboard accepts (the docs conflict on the
   port).
2. That paste-back works from a phone browser.
3. Whether a playlist the user does not own returns its tracks.
4. The real search limit.
5. What a refresh returns (new refresh token or not).
6. Whether `PUT /me/player/play` with an offset works on the Soloist device.

Creating that Spotify app is the account owner's action.

## Size

Rough guess: 500 to 800 lines of Go with tests (client, token store entry,
setup page fields, the third backend), plus docs and the script question.

## Sources

Spotify for Developers, read 2026-12-21: Web API changelogs for February and
December 2026, access tiers, scopes, redirect URIs, refresh tokens, "Web API
quota updates for Development Mode" (2026-07-23), "Introducing refresh token
expiration" (2026-06-18), Design & Branding Guidelines, Developer Policy.

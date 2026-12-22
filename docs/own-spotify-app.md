# Browse with your own Spotify app

Snapify can list and search your Spotify library by itself, without the Spotify
card app. Spotify asks each user to make a free "app" of their own for this, on
its developer site. You do that once, from your phone, in about three minutes.

Playback doesn't change: Encore on your server still plays the music.

## You need

- **Spotify Premium** on the account that makes the app. Spotify requires it
  for its Web API.
- The **same Spotify account** on the Q2 and on your Encore server. Snapify
  starts music on that account's Encore speaker, so another account can't
  reach it.
- A phone on the **same Wi-Fi as the Q2**.

Spotify lets each app serve up to five people, whom you add under **User
Management** on the app's page.

## Set it up

1. On the Q2, open **Snapify → Settings → Account → Sign in from your phone**, then **Scan to sign in to Spotify**.
2. Scan the code. Or type the address shown beside it into the phone's browser
   and enter the PIN.
3. **Make the app.** Tap **Open Spotify's site**, sign in there, and fill in
   Spotify's form. Each **Copy** button on the Q2's page copies what to paste:

   | Spotify's field | What to put |
   |---|---|
   | App name and App description | `My Q2 browser`, or anything you like |
   | Redirect URI | `https://js-surya.github.io/q2-snapify/callback` |
   | Which API or SDKs | Tick **Web API** |
   | Website | Leave it empty: it's optional |

   The redirect URI must be exactly that, with no slash at the end. If Spotify
   shows an **Add** button beside it, tap it. Agree to Spotify's terms if
   you're happy with them, tap **Save**, then go back to the Q2's page and tap
   **I've made it**.

4. **Client ID.** Spotify opens your app's page, where the **Client ID** is
   shown. It's also under **Settings → Basic Information**. Copy it into the
   Q2's page and tap **Next**. The page checks its shape as you type. Snapify
   never needs the client secret, so leave it where it is.
5. **Sign in.** Tap **Sign in**, use the account your Encore server plays from,
   and agree. When the phone says "You're signed in", press Back on the Q2 and
   open Snapify.

The page stays open for 20 minutes. If it closes, start again from step 1; the
Client ID is remembered. To switch to a different Spotify app, tap
**Use another Spotify app** on the sign-in step.

## If the phone doesn't come back to the Q2

After you agree, Spotify opens a small page that sends the phone back to your
Q2. If nothing happens, tap **Continue to your Q2**. If that fails, tap **Copy**
under the code, scan the Q2's code again, open **Didn't come back here?** and
paste it there.

"Invalid redirect URI" means the redirect URI in your Spotify app isn't exactly
the one above.

## What Snapify may do

It asks to read your library, playlists and followed artists, and to start
playback, which it needs to start a list from the song you pick. It can't change
your library and never sees your password.

## Privacy

The setup pages say "Nothing personal is sent to Snapify's makers". This is
what that means:

- **The setup pages** come from your Q2 over your home Wi-Fi. What you type
  there goes to the Q2 and nowhere else.
- **The sign-in** happens on Spotify's own site. The Q2 makes a one-time secret
  and sends Spotify only a fingerprint of it, so the code Spotify returns works
  only together with that secret, which never leaves your Q2.
- **The return page** at `js-surya.github.io/q2-snapify/callback` is a static
  page that moves the phone on to the Q2. GitHub Pages hosts it, on the
  project's own domain behind Cloudflare. Spotify puts two things in its
  address: the one-time code, and your Q2's home-network address with a random
  check value. So GitHub, Cloudflare and the domain's owner could log those, as
  for any web address. Neither is any use without the secret on your Q2, or
  outside your home network. No account name, password or token passes through
  it. The page has no server code, stores nothing, and only its own script may
  run on it.
- **Your sign-in** is sealed in Q2 Vault when that's installed, else kept
  unencrypted on the card in `.snapify/spotify-token`.
- **Your Client ID** is saved on your Q2 and goes only to Spotify, in the
  sign-in link. Snapify's makers never see it or your Spotify account.

While you're signed in this way, Snapify doesn't run its copy of the Spotify
card app's librespot, which leaves the Q2 more memory.

## Signing in again

Spotify ends each sign-in 180 days after you agree, however often it's used
since. Snapify's menu tells you two weeks before. **Snapify → Settings → Account → Sign in again** shows a code to scan; then tap **Sign in** and agree. The Client ID is
remembered, so it takes a few seconds.

**Sign out** in the same place goes back to browsing with the Spotify card app,
if it's installed.

## Good to know

- **No lists Spotify makes.** Since November 2024 Spotify hides Daily Mix,
  Discover Weekly and its editorial playlists from apps like this: search
  doesn't find them, and they don't open. Use the Spotify card app for those.
  Your own playlists, other people's, albums, artists and Liked Songs all work.
- Liked Songs plays the song you pick and up to 49 after it.
- Spotify limits how much each app may ask per day. If Snapify says the limit is
  used up, try again later.

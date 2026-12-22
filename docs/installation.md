# Install Snapify on a Q2

Snapify is a card app for Q2 Pod 2.0.2 and later. It browses Spotify with the
Spotify card app's librespot and plays through your own Encore server, so the
Q2 receives Spotify's audio unaltered. It adds one row, **Snapify**, to
Streaming, beside Spotify. It doesn't change the Spotify app or the firmware.

**Spotify Premium is required.** Snapify does not implement a PlayPlay DRM
bypass: playback and decryption are done by Spotify's official Soloist client,
inside Encore, and Snapify receives its audio through Encore and Snapcast. This
is an independent project, not endorsed by Spotify.

## Requirements

- Q2 Pod **2.0.2 or later**. Earlier versions are not supported by this
  version of Snapify.
- One way to browse:
  - the **Spotify** card app from **Library → App Store**, opened once and
    signed in. Snapify browses with its librespot and a copy of its login. It
    never runs or changes the Spotify app; or
  - [your own Spotify app](own-spotify-app.md), made on Spotify's site.
- Recommended: [Q2 Vault](https://github.com/js-surya/q2-vault/releases), which
  seals the Encore control token. Without it the token is kept unencrypted in
  `.snapify/encore-token`, where anyone with the card can read it. Install
  Vault later and Snapify moves the token in within a minute and deletes that
  file; **Snapify → Settings → Server** shows where the token is.
- Your own [Encore](https://github.com/applied-chaos/encore) server with Spotify
  Premium and a Soloist API key: see
  [how to get one](../README.md#get-a-soloist-api-key) and [server setup](server-setup.md).
- Wired headphones, Bluetooth headphones or a USB DAC. The headphone jack
  receives 24-bit audio directly. Bluetooth and USB play through the firmware's
  16-bit output.

## 1. Install the card app

Shut down the Q2 and mount its SD card. Check the ZIP against `SHA256SUMS` from
the release (`shasum -a 256 -c SHA256SUMS`), then extract it at the card's root, so that `.snapify/q2app` and
`.snapify/q2-snapify` are directly below it. Hidden folders show in Finder with
Command-Shift-period. When updating, extract over the existing folder: keep its
`settings.json` and `cache`.

Eject the card and start the Q2. **Snapify** is on Streaming.

## 2. Set up your server

Run the [server setup script](server-setup.md) on your Encore server. Prefer
your own Compose files, a reverse proxy or Tailscale? See
[manual setup](server-manual.md).

## 3. Link the Q2

The script's last step links the Q2: on the Q2, open
**Snapify → Settings → Server → Link from your phone** and type the address and PIN it
shows into the script. A phone on the same Wi-Fi can also scan the code there
and fill in a one-use form. Both send the values straight to the Q2 (into Vault when it's installed),
expire after five minutes, and use plain HTTP, so use them on a trusted network
only. Wi-Fi client isolation can block them.

To enter the values by hand, open **Snapify → Settings → Server**:

1. Set **Encore address** to `ws://` and the server's
   address and console port on a LAN, or your own `wss://` address through
   HTTPS or Tailscale. Don't add `?token=...`.
2. Set **Control token** to the full control token: `proxy.token` in
   Encore's `config.yaml`, also under **Settings → Soloist** in Encore's console.
   It is not the read-only token, the console password or the Soloist API key.
   See [Encore's control authentication](https://github.com/applied-chaos/encore/blob/main/site/advanced/websocket.md).
3. Leave **Server → Snapcast server** blank. Snapify then
   takes audio from the same address at `/stream`.
4. Check that the Encore status says **Connected**.

All addresses in these guides are examples. Each user supplies their own
server, token, Spotify login and Soloist API key.

### Tailscale

With [Q2 Tailscale](https://github.com/js-surya/q2-tailscale) on the Q2, use your
Encore server's `wss://` tailnet address as the Encore address and leave the
Snapcast server blank: control and audio share that one address. No port
forwards are needed. See [manual setup](server-manual.md#through-a-reverse-proxy-or-tailscale)
for publishing Encore on your tailnet, and the battery cost of streaming over it.

## 4. Play

Open **Snapify**, choose a playlist and select a song. Now Playing opens with
its title, artwork and controls: Play/Pause and the side buttons control
Encore, and pushing Centre twice scrubs. **Snapify → Settings → Sound → Receiving** shows "16-bit · unaltered" or
"24-bit · unaltered" when the samples arrive as Soloist produced them.

Snapify holds Spotify's volume at 100%, so the Q2's volume is the only one that
changes. A phone can still move it; Snapify sets it back.

If sound also comes from a computer, close its Snapweb or Encore browser player:
Snapcast sends the same stream to every client. Pausing Spotify pauses it for
all of them.

## What Snapify leaves to the Spotify app

Downloads, offline playback and playing without a server are the Spotify card
app's. Use it for those. Snapify and Spotify can both be on the card; only one
plays at a time.

Mono Audio isn't applied to Snapify on the headphone jack, which plays its
24-bit audio directly.

## If Spotify refuses your account

Spotify refuses some accounts' audio to librespot, which the Spotify card app
plays with ("Spotify refused this account"). It's on Spotify's side, and
Snapify doesn't try to get around it.

Snapify never plays with librespot: Encore plays through Spotify's own client
(Soloist), with its own sign-in. For browsing, use
[your own Spotify app](own-spotify-app.md): it asks Spotify's Web API, so
nothing in Snapify then touches librespot, and you don't need the Spotify card
app at all. This hasn't been tested with a refused account yet. If anything
fails, choose songs in Spotify on your phone and play them to your Encore
server: the Q2 still shows Now Playing and controls.

## Uninstall

Stop Snapify from its row, shut down, and delete the `.snapify` folder from
the card. Once Snapify is in the App Store and you installed it there,
**Library → App Store → Snapify → Remove** does the same. Either way its settings, cache and a token kept outside Vault
(`encore-token`, `spotify-token`) go with it. The encrypted token Vault holds stays: remove it
through Vault if you no longer need it. The Spotify app is unaffected.

To undo the server's changes as well, see
[server setup](server-setup.md#later-run-again-link-undo).

Earlier versions of Snapify replaced the Spotify launcher in `.spotify`. On Q2
Pod 2.0.2 the Spotify card app moves its login out of `.spotify` and deletes
that folder, so nothing of the old adapter stays. Old `.snapify/spotify-backup`
and `.snapify/q2-catalog` files are no longer used and can be deleted.

## Troubleshooting

| Symptom | Check |
|---|---|
| No Snapify row | `.snapify/q2app` is directly below the card root, and Q2 Pod is 2.0.2 or later. |
| "Install Spotify from the App Store" | Install the Spotify card app, open it once and sign in, or open **Or browse without it** to use [your own Spotify app](own-spotify-app.md). |
| Vault or token error | The full Encore control token was saved. With Vault installed, Vault is running. |
| Encore rejects the token | Use the control token, not the console password, API key or read-only token. |
| Cannot reach Encore | Check the Q2's Wi-Fi, the address and port, the HTTPS/WSS endpoint and the Tailscale route. |
| Connected but silent | Encore's Listener is on (the server script turns it on), Soloist is paired and playing, and the Snapcast server field is blank or correct. |
| Loud distorted sound | Stop playback. The Snapcast template must use `sampleformat=44100:32:2&codec=pcm`, not a 24-bit format: Snapcast 0.35 corrupts 24-bit PipeWire capture. |
| Receiving says "Altered" | Spotify's volume or normalization was changed, or the track has no lossless version. See [what "unaltered" means](server-setup.md#what-unaltered-means). |
| Sound from both the Q2 and a computer | Close the computer's browser player; it is a second Snapcast client. |

When reporting a problem, include the firmware and Encore versions, the
connection status and the audio format. Redact tokens, login files,
`settings.json`, server secrets and private addresses before sharing logs or
screenshots. **Snapify → Settings → Server → Test connection** writes a report without tokens, server addresses or track
identifiers to `/tmp/q2-snapify-diagnostics.json`.

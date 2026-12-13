# Snapify

Spotify through your own Encore server, unaltered, as a Q2 Pod card app.

Snapify is a **Snapify** row on the Q2's Streaming page. It browses Spotify with
the Spotify card app's librespot, and plays through Encore: Spotify's official
Soloist client plays on your server, and Snapcast carries its audio to the Q2
through Encore's own address. The Q2's Now Playing, buttons and scrubbing work
as for any card app. Your Encore control token is sealed in
[Q2 Vault](https://github.com/js-surya/q2-vault) when it's installed, else kept
in a plain file on the card and moved into Vault once you install it.

**Spotify Premium is required.** Snapify does not implement a bypass of
Spotify's PlayPlay DRM: Soloist handles playback and decryption, and Snapify
receives the resulting audio. Snapify is not affiliated with or endorsed by
Spotify.

For Q2 Pod 2.0.2 and later. Tested on a Shanling Q2 with a Raspberry Pi 5
running Encore.

## What you need

- A Shanling Q2 on **Q2 Pod 2.0.2** or later.
- The **Spotify** card app from the Q2's App Store, signed in once. Snapify
  browses with it.
- **Spotify Premium** and your own **Soloist API key**
  ([how to get one](#get-a-soloist-api-key)).
- A **64-bit Linux machine** that is always on, such as a Raspberry Pi 4 or 5,
  with Docker. It runs [Encore](https://github.com/applied-chaos/encore); the
  setup script installs Encore if it isn't there. macOS and Windows can't run
  Encore.
- Recommended: **Q2 Vault** from the App Store, which seals the Encore token.
- Wired headphones, Bluetooth headphones or a USB DAC.

## Download and setup

1. Install **Spotify** from the Q2's App Store, open it once and sign in.
   Snapify browses with it.
2. [Install Snapify](docs/installation.md) from
   [Releases](https://github.com/js-surya/q2-snapify/releases): extract it at
   the card's root.
3. On your Encore server, run the [setup script](docs/server-setup.md): one
   command for a new or existing Encore, on Encore's stock image, with `--undo`.
4. On the Q2, open **Snapify → Settings → Set up from your phone** and type the
   address and PIN it shows into the script. Then play a song from Snapify.

## Get a Soloist API key

Encore plays through Soloist, Spotify's own headless client, which needs an
API key of your own. The setup script asks for it once, if Encore doesn't
have one yet.

1. Sign in at the
   [Spotify for Developers dashboard](https://developer.spotify.com/dashboard)
   with the Spotify Premium account you will listen with.
2. Open [Spotify Soloist API Key](https://developer.spotify.com/dashboard/soloist).
   Accept Spotify's terms if it asks.
3. Generate a key and copy it. There is no app, client ID or client secret to
   create: the key is all Soloist needs.
4. Paste it when the [setup script](docs/server-setup.md) asks for
   "Soloist API key". The script reads it without showing it and writes it
   only to Encore's `config.yaml` (`soloist.api_key`). In a
   [manual setup](docs/server-manual.md) you put it there yourself.

Keep the key secret, like a password: don't share it, post it, put it in a
screenshot or a public repository, or type it on a command line that is saved
in your shell history. Each person needs their own key. If it leaks, revoke or
replace it on the same dashboard page and give Encore the new one. See
Spotify's [Soloist guide](https://developer.spotify.com/documentation/soloist).

The Soloist key isn't the Encore control token the Q2 uses: the setup script
sends that token to the Q2 for you.

## Security

- **Keep Encore on your home network or Tailscale.** Anyone who can reach
  Encore's address can listen to its audio at `/stream`, which needs no token.
  Never forward Encore's port to the internet; for listening away from home,
  use Tailscale (see [manual setup](docs/server-manual.md)).
- The Encore **control token** lets anyone with it play, pause and skip.
  Snapify seals it in Q2 Vault; without Vault it is a plain file on the card,
  `.snapify/encore-token`, until Vault is installed. Linking the Q2 sends the
  token over your Wi-Fi unencrypted, once, guarded by a six-digit PIN that
  expires after five minutes.
- Your **Soloist API key** stays on the server, in Encore's `config.yaml`.
  The setup script never prints it or puts it on a command line.
- The script backs up what it changes; `--undo` restores it and deletes the
  backups, which hold the key and token.

See [installation](docs/installation.md#uninstall) to uninstall, and its
[troubleshooting](docs/installation.md#troubleshooting) table.

Prefer your own Compose files, a reverse proxy or Tailscale? See
[manual setup](docs/server-manual.md). Audio travels as 44.1 kHz, 32-bit PCM
(about 2.8 Mbit/s), and the Q2 shows per track whether it arrived unaltered.

The package does not include Spotify logins, API keys, Soloist, an Encore image
or librespot. You use your own server and account.

## What works

- Browsing, search, artwork, track information and the queue, with an icon
  for each of the menu's rows.
- The Q2's Now Playing for Snapify's track, with Play/Pause, Next, Previous,
  the side buttons and scrubbing.
- Playback outside Snapify's page and with the screen locked.
- Spotify Lossless at 16 or 24 bits, 44.1 kHz, received sample for sample, with
  a per-track "16-bit · unaltered" / "24-bit · unaltered" check. Spotify's
  volume is held at 100% so only the Q2's volume changes. The headphone jack
  plays it at 24-bit.
- Bluetooth headphones and USB DACs, through the firmware's sink and volume:
  connect them as usual and Snapify follows the Q2's output, no setting
  needed. The firmware's sink plays 16-bit, and Bluetooth itself re-encodes
  the audio with the headphones' codec, so it isn't bit-perfect there; the
  "unaltered" check still describes what arrived from Encore.
- Encore connection status, automatic reconnect, and the token in Vault, or
  on the card until Vault is installed.

## Current limits

- Downloads, offline playback and playing without a server are the Spotify card
  app's: use it for those.
- Mono Audio isn't applied on the headphone jack.
- Position compensation estimates buffering and sink delay. Bluetooth codec and
  headset latency are not directly measured; a manual sync offset is available.
- Snapcast synchronisation and behaviour through long network stalls are not
  fully validated. This is not a replacement for a full multiroom Snapclient.
- Not yet tested with an account Spotify refuses to librespot.

"Unaltered" means the samples Soloist produced reached the Q2 unchanged. It
does not prove that Spotify supplied a lossless source, or check the analogue
DAC output. See [validation](docs/24-bit-validation.md).

## Build

Use Go 1.25 or newer, Python 3 and a POSIX shell:

```sh
go test -race ./...
go vet ./...
bash tests/server-script.sh
./build.sh
```

Outputs are `dist/q2-snapify.zip`, `dist/snapify-server.sh` with its
`dist/snapify-server.sh.sha256`, and `dist/SHA256SUMS` for both, for the release.
Packaging uses explicit file lists. Runtime settings and saved sessions are excluded. The MIPS build includes the Q2 NaN2008 ELF flag.

## Project scope

Snapify is its own card app in `.snapify`. It reads the Spotify card app's
librespot and a copy of its login, and changes nothing in `.librespot`,
upstream q2-librespot or Q2 Pod firmware. The server setup uses Encore's stock image. See [NOTICE](NOTICE) and the included
licences for attribution. Snapify is an independent project.

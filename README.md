# Snapify

Spotify through your own Encore server, unaltered, as a Q2 Pod card app.

Snapify is a card app for the Shanling Q2 running Q2 Pod. Browse Spotify on
the Q2 and play it through your own
[Encore](https://github.com/applied-chaos/encore) server: Spotify's official
Soloist client plays there, and the audio reaches the Q2 sample for sample.
Open it from **Streaming → Snapify**. Now Playing, the buttons and scrubbing
work as for any other card app.

**Spotify Premium is required.** Snapify does not implement a bypass of
Spotify's PlayPlay DRM: Soloist handles playback and decryption, and Snapify
receives the resulting audio. Snapify is not affiliated with or endorsed by
Spotify.

For Q2 Pod 2.0.2 and later. Tested on a Shanling Q2 with a Raspberry Pi 5
running Encore.

## What you need

| | |
|---|---|
| **Q2** | A Shanling Q2 on **Q2 Pod 2.0.2** or later, with wired headphones, Bluetooth headphones or a USB DAC |
| **Spotify app** | The **Spotify** card app from the Q2's App Store, signed in once. Snapify browses with it |
| **Spotify account** | **Spotify Premium**, and your own **Soloist API key** ([how to get one](#get-a-soloist-api-key)) |
| **Server** | A **64-bit Linux machine** that stays on, such as a Raspberry Pi 4 or 5, with **Docker** ([install it](#2-on-the-server-install-docker)). On a Mac or Windows PC, use a [Linux VM](docs/server-setup.md#mac-or-windows) |
| **Recommended** | **Q2 Vault** from the App Store, which seals the Encore token |

You don't need Encore yet: the setup script installs it if it isn't there.

## Setup

### 1. On the Q2: install the apps

1. Install **Spotify** from the Q2's App Store, open it once and sign in.
2. Download `q2-snapify.zip` from
   [Releases](https://github.com/js-surya/q2-snapify/releases/latest) and
   extract it at the root of the Q2's SD card
   ([installation](docs/installation.md)).
3. Start the Q2: **Snapify** is on Streaming.

### 2. On the server: install Docker

Skip this if `docker compose version` already works.

```sh
curl -fsSL https://get.docker.com | sh
```

That's Docker's own install script; it includes Docker Compose.

### 3. On the server: run the setup script

```sh
base=https://github.com/js-surya/q2-snapify/releases/latest/download
curl -fsSLO "$base/snapify-server.sh" -fsSLO "$base/snapify-server.sh.sha256"
sha256sum -c snapify-server.sh.sha256
bash snapify-server.sh
```

Or in one line, without checking the download first:

```sh
bash <(curl -fsSL https://github.com/js-surya/q2-snapify/releases/latest/download/snapify-server.sh)
```

The script works in six steps and shows each one:

| Step | What you do |
|---|---|
| 1 · Encore | Nothing, or press Enter to let it install Encore |
| 2 · Console login and Soloist key | Choose a login for Encore's console, paste your Soloist key, and name the server in Spotify (Enter for **Snapify**) |
| 3 · Settings for unaltered audio | Nothing |
| 4 · Pair with Spotify | On your phone: Spotify → devices icon → pick **Snapify** → play anything |
| 5 · Checks | Nothing: each check shows ✓ |
| 6 · Link your Q2 | On the Q2: **Snapify → Settings → Set up from your phone**. Type its address and PIN into the script |

Details, Tailscale and troubleshooting: [server setup](docs/server-setup.md).

### 4. Play

Play a song from **Snapify** on the Q2. **Snapify → Settings → Snapcast
connection → Playback preferences** shows `16-bit · unaltered` or
`24-bit · unaltered` for the playing track.

## Uninstall

**On the server**, put back everything the script changed:

```sh
bash <(curl -fsSL https://github.com/js-surya/q2-snapify/releases/latest/download/snapify-server.sh) --undo
```

(or `bash snapify-server.sh --undo`, if you kept the file). Encore keeps
running as it was before Snapify.

If the script installed Encore for you and you want it gone too, this removes
Encore with its settings, Soloist key and Spotify pairing, and can't be undone:

```sh
cd ~/encore && docker compose down -v && cd ~ && rm -rf ~/encore
```

**On the Q2:** delete the `.snapify` folder from the card, or, once Snapify is
in the App Store and you installed it there, **Library → App Store → Snapify →
Remove**. See [uninstall](docs/installation.md#uninstall)
for the token Vault keeps.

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

- Snapify's ZIP includes no Spotify logins, API keys, Soloist, Encore image or
  librespot: you use your own server and account.

## How it works

```mermaid
flowchart TB
    pick["<b>1 · You pick a song</b><br/>in Snapify on the Q2"]
    play["<b>2 · Your server plays it</b><br/>Encore runs Spotify's<br/>own player"]
    spotify(["Spotify"])
    send["<b>3 · The sound comes back</b><br/>over Wi-Fi or Tailscale,<br/>sample for sample"]
    hear["<b>4 · You hear it</b><br/>headphones, Bluetooth<br/>or a USB DAC"]

    pick -- "play" --> play
    spotify -- "lossless music" --> play
    play --> send --> hear

    classDef q2 fill:#2f5d8a,stroke:#2f5d8a,color:#fff
    classDef server fill:#6b4f9e,stroke:#6b4f9e,color:#fff
    classDef cloud fill:#f4f4f6,stroke:#9a9aa5,color:#333
    class pick,hear q2
    class play,send server
    class spotify cloud
```

Blue happens on the Q2, purple on your server.

1. **You pick a song** in Snapify on the Q2. You browse your library and search
   as in the Spotify app, which Snapify borrows for browsing.
2. **Your server plays it.** Encore runs Soloist, Spotify's official player,
   which fetches the song from Spotify and handles its protection. Spotify's
   volume stays at 100%, so nothing is turned down.
3. **The sound comes back** to the Q2 over your Wi-Fi, or Tailscale when
   you're away, exactly as Soloist made it.
4. **You hear it**, and set the volume on the Q2 as usual. Snapify shows
   "16-bit · unaltered" or "24-bit · unaltered" when every sample arrived
   unchanged.

Under the hood: browsing uses the Spotify card app's librespot, read-only,
with a copy of its login. On the server, the audio runs at a fixed 44.1 kHz,
Spotify's rate, and Snapcast sends it through Encore's own address as 32-bit
PCM (about 2.8 Mbit/s), which carries 16-bit and 24-bit music exactly. The
headphone jack plays it at 24-bit; Bluetooth and USB through the firmware's
16-bit output.

The Encore control token is sealed in [Q2 Vault](https://github.com/js-surya/q2-vault)
when it's installed, else kept on the card and moved into Vault once you
install it.

Prefer your own Compose files or reverse proxy? See
[manual setup](docs/server-manual.md). Problems on the Q2: see the
[troubleshooting](docs/installation.md#troubleshooting) table.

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

# Snapify

Encore / Soloist audio for Q2 Pod's native Spotify interface.

Snapify keeps Spotify's browsing and Now Playing pages on the Q2. Your existing
Spotify card backend handles browsing; Encore handles playback, queue, artwork
and position; Snapcast carries the audio through Encore's own address. Your Encore control token is stored
in [Q2 Vault](https://github.com/js-surya/q2-vault).

**Spotify Premium is required for this setup.** Snapify does not implement a
bypass of Spotify's PlayPlay DRM. In Encore mode, Spotify's official Soloist
client handles Spotify playback and decryption; Snapify receives the resulting
audio through Encore and Snapcast. Snapify is not affiliated with or endorsed
by Spotify.

**Development branch.** The published q2-v0.1 release has wired playback only.
This branch adds Bluetooth and the [userspace improvements](docs/userspace-improvements.md).
Physical testing uses a Shanling Q2 with development Q2 Pod firmware and a
Raspberry Pi 5 running Encore. Bluetooth audio was confirmed with Sony WH-1000XM4
headphones. USB output and stock firmware combinations remain unvalidated.
No firmware patch is installed by Snapify.

## Download and setup

1. [Install the card package](docs/installation.md) from
   [Releases](https://github.com/js-surya/q2-snapify/releases). It keeps the
   original Spotify backend for browsing.
2. On your Encore server, run the [setup script](docs/server-setup.md): one
   command for a new or existing Encore, on Encore's stock image, with `--undo`.
3. On the Q2, open **Streaming → Snapify Setup → Set up from your phone** and
   type the address and PIN it shows into the script. Then open **Streaming → Spotify**.

Prefer your own Compose files, a reverse proxy or Tailscale? See
[manual setup](docs/server-manual.md). Audio travels as 44.1 kHz, 32-bit PCM
(about 2.8 Mbit/s), and the Q2 shows per track whether it arrived unaltered.

The package does not include Spotify logins, API keys, Soloist, a prebuilt
Encore image or the original librespot binary. You use your own server and
account. The installer copies the browsing helper from your own existing
Spotify installation and preserves the originals for restoration.

## What works

- Native Spotify browsing, artwork, track information and playback controls.
- Playback outside the Spotify screen and with the screen locked.
- Local Spotify or Encore playback, selected through Snapify Setup or Spotify's
  Settings → Playback backend while a track is loaded.
- Bluetooth output through the firmware's existing sink and volume controls.
- Spotify Lossless at 16 or 24 bits, 44.1 kHz, received sample for sample, with
  a per-track "16-bit · unaltered" / "24-bit · unaltered" check. Spotify's
  volume is held at 100% so only the Q2's volume changes.
- Encore connection status, automatic reconnect and Vault-backed token storage.

## Current limits

- Context transfer uses Spotify Connect and is verified before success is reported.
  Soloist versions that do not retain the playlist fall back to the selected track
  with an explicit message. See the development notes for testing status.
- Offline downloads use local playback. Automatic fallback is optional and does
  not upgrade the local stream to lossless.
- Position compensation estimates buffering and sink delay. Bluetooth codec and
  headset latency are not directly measured; a manual sync offset is available.
- Snapcast synchronisation and behaviour through long network stalls are not
  fully validated. This is not a replacement for a full multiroom Snapclient.
- Standalone Soloist audio-server setup is described, but direct standalone
  Soloist control is not validated as a replacement for Encore's endpoint.
- Updating/removing Spotify through Q2's App Store can replace/remove the local
  adapter. Read the [update and restore instructions](docs/installation.md).

"Unaltered" means the samples Soloist produced reached the Q2 unchanged. It
does not prove that Spotify supplied a lossless source, or check the analogue
DAC output. See [validation](docs/24-bit-validation.md).

## Build

Use Go 1.25 or newer, Python 3 and a POSIX shell:

```sh
go test -race ./...
go vet ./...
python3 -B tests/test_install.py
./build.sh
```

Outputs are `dist/q2-snapify.zip`, and `dist/snapify-server.sh` with its
`dist/snapify-server.sh.sha256` for the release.
Packaging uses explicit file lists. Runtime settings, saved sessions and
Spotify backups are excluded. The MIPS build includes the Q2 NaN2008 ELF flag.

## Project scope

The adapter replaces files only in the user's local Spotify card installation.
Original files are backed up. It does not modify upstream q2-spotify,
librespot or Q2 Pod firmware. The server setup uses Encore's stock image. See [NOTICE](NOTICE) and the included
licences for attribution. Snapify is an independent project.

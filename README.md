# Snapify

Encore / Soloist audio for Q2 Pod's native Spotify interface.

Snapify keeps Spotify's browsing and Now Playing pages on the Q2. Your existing
Spotify card backend handles browsing; Encore handles playback, queue, artwork
and position; Snapcast carries FLAC audio. Your Encore control token is stored
in [Q2 Vault](https://github.com/js-surya/q2-vault).

**Spotify Premium is required for this setup.** Snapify does not implement a
bypass of Spotify's PlayPlay DRM. In Encore mode, Spotify's official Soloist
client handles Spotify playback and decryption; Snapify receives the resulting
audio through Encore and Snapcast. Snapify is not affiliated with or endorsed
by Spotify.

**Early prerelease.** Tested on a physical Shanling Q2 with development Q2 Pod
firmware and a Raspberry Pi 5 running Encore. Wired-headphone output is tested.
Bluetooth, USB output, other devices and stock firmware combinations are not
validated for this release. No firmware patch is installed by Snapify.

## Download and setup

Download the card ZIP and, if using the patched 24-bit server profile, the
server setup ZIP from [Releases](https://github.com/js-surya/q2-snapify/releases).

1. [Install the card app and preserve the original Spotify backend](docs/installation.md).
2. [Configure Encore, Snapcast and the 44.1 kHz/24-bit server profile](docs/lossless-audio.md).
3. Enter your own Encore address, control token and Snapcast address in
   **Library → Apps → Snapify Setup**. Select **Encore / Soloist**, stop
   Streaming Services, then open **Streaming → Spotify**.

The package does not include Spotify logins, API keys, Soloist, a prebuilt
Encore image or the original librespot binary. You use your own server and
account. The installer copies the browsing helper from your own existing
Spotify installation and preserves the originals for restoration.

## What works

- Native Spotify browsing, artwork, track information and playback controls.
- Playback outside the Spotify screen and with the screen locked.
- Local Spotify or Encore playback, selected through Snapify Setup.
- FLAC reception at 16 or 24 bits. The supplied server profile fixes the rate
  at 44.1 kHz; it does not follow source sample-rate changes automatically.
- Encore connection status, automatic reconnect and Vault-backed token storage.

## Current limits

- Switching backends requires stopping Streaming Services and reopening Spotify.
- Selecting an individual playlist track sends its URI; the selected playlist
  offset/context is not preserved by the current control path.
- Offline downloads play in Local Spotify mode, not Encore mode.
- The displayed position can lead the sound by the network/audio buffer delay.
- Snapcast synchronisation and behaviour through long network stalls are not
  fully validated. This is not a replacement for a full multiroom Snapclient.
- Standalone Soloist audio-server setup is described, but direct standalone
  Soloist control is not validated as a replacement for Encore's endpoint.
- Updating/removing Spotify through Q2's App Store can replace/remove the local
  adapter. Read the [update and restore instructions](docs/installation.md).

FLAC transport does not prove that Spotify supplied a lossless source. The
24-bit server fix and [physical-device validation](docs/24-bit-validation.md)
confirm sample preservation for the tested stream segment, not the original
track's encoding or the analogue DAC output.

## Build

Use Go 1.25 or newer, Python 3 and a POSIX shell:

```sh
go test -race ./...
go vet ./...
python3 -B tests/test_install.py
./build.sh
```

Outputs are `dist/q2-snapify.zip` and `dist/snapify-server-setup.zip`.
Packaging uses explicit file lists. Runtime settings, saved sessions and
Spotify backups are excluded. The MIPS build includes the Q2 NaN2008 ELF flag.

## Project scope

The adapter replaces files only in the user's local Spotify card installation.
Original files are backed up. It does not modify upstream q2-spotify,
librespot or Q2 Pod firmware. The optional server recipe builds a separate,
locally patched Snapserver for Encore. See [NOTICE](NOTICE) and the included
licences for attribution. Snapify is an independent project.
